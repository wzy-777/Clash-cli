package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/chen08209/flclash-tui/internal/catalog"
	"github.com/chen08209/flclash-tui/internal/runtimecfg"
	"github.com/chen08209/flclash-tui/internal/script"
)

const (
	ScriptTemplate  = "const main = (config) => {\n  return config;\n}"
	maxScriptBytes  = catalog.MaxScriptBytes
	scriptFetchTime = 30 * time.Second
)

type ScriptRequest struct {
	Label   string `json:"label"`
	Content string `json:"content"`
	URL     string `json:"url,omitempty"`
}

func (a *App) Scripts() ([]catalog.Script, error) {
	store, err := a.catalog.Load()
	if err != nil {
		return nil, err
	}
	return append([]catalog.Script{}, store.Scripts...), nil
}

func (a *App) AddScript(request ScriptRequest) (catalog.Script, error) {
	label := strings.TrimSpace(request.Label)
	if label == "" {
		return catalog.Script{}, errors.New("script label is empty")
	}
	address := strings.TrimSpace(request.URL)
	content := request.Content
	if address != "" {
		fetched, err := fetchScriptURL(address)
		if err != nil {
			return catalog.Script{}, err
		}
		content = fetched
	}
	if len(content) > maxScriptBytes {
		return catalog.Script{}, fmt.Errorf("script is larger than %d KiB", maxScriptBytes>>10)
	}
	entry := catalog.Script{
		ID:      catalog.NewID(),
		Label:   label,
		Content: content,
		URL:     address,
		Updated: time.Now(),
	}
	if err := a.updateScripts(func(store *catalog.Store) error {
		if store.ScriptByLabel(label) != nil {
			return fmt.Errorf("script label %q is already in use", label)
		}
		entry.Order = catalog.NextOrder(store.Scripts, func(item catalog.Script) int { return item.Order })
		store.Scripts = append(store.Scripts, entry)
		return catalogValidationError(store)
	}); err != nil {
		return catalog.Script{}, err
	}
	return entry, nil
}

func (a *App) UpdateScript(reference string, request ScriptRequest) (catalog.Script, error) {
	label := strings.TrimSpace(request.Label)
	if label == "" {
		return catalog.Script{}, errors.New("script label is empty")
	}
	if len(request.Content) > maxScriptBytes {
		return catalog.Script{}, fmt.Errorf("script is larger than %d KiB", maxScriptBytes>>10)
	}
	var updated catalog.Script
	if err := a.updateScripts(func(store *catalog.Store) error {
		entry := store.FindScript(reference)
		if entry == nil {
			return scriptNotFound(reference)
		}
		if other := store.ScriptByLabel(label); other != nil && other.ID != entry.ID {
			return fmt.Errorf("script label %q is already in use", label)
		}
		entry.Label = label
		entry.Content = request.Content
		entry.URL = strings.TrimSpace(request.URL)
		entry.Updated = time.Now()
		updated = *entry
		return catalogValidationError(store)
	}); err != nil {
		return catalog.Script{}, err
	}
	return updated, nil
}

func (a *App) FetchScript(reference string) (catalog.Script, error) {
	store, err := a.catalog.Load()
	if err != nil {
		return catalog.Script{}, err
	}
	entry := store.FindScript(reference)
	if entry == nil {
		return catalog.Script{}, scriptNotFound(reference)
	}
	if entry.URL == "" {
		return catalog.Script{}, fmt.Errorf("script %q has no URL", entry.Label)
	}
	content, err := fetchScriptURL(entry.URL)
	if err != nil {
		return catalog.Script{}, err
	}
	var updated catalog.Script
	if err := a.updateScripts(func(store *catalog.Store) error {
		current := store.ScriptByID(entry.ID)
		if current == nil {
			return scriptNotFound(reference)
		}
		current.Content = content
		current.Updated = time.Now()
		updated = *current
		return nil
	}); err != nil {
		return catalog.Script{}, err
	}
	return updated, nil
}

func (a *App) DeleteScript(reference string) error {
	return a.updateScripts(func(store *catalog.Store) error {
		entry := store.FindScript(reference)
		if entry == nil {
			return scriptNotFound(reference)
		}
		id := entry.ID
		kept := store.Scripts[:0]
		for _, current := range store.Scripts {
			if current.ID != id {
				kept = append(kept, current)
			}
		}
		store.Scripts = kept
		for index := range store.Profiles {
			if store.Profiles[index].ScriptID == id {
				store.Profiles[index].ScriptID = ""
			}
		}
		return nil
	})
}

func (a *App) SetProfileScript(reference, scriptReference string) error {
	scriptReference = strings.TrimSpace(scriptReference)
	var selected *catalog.Script
	if scriptReference != "" && scriptReference != "-" {
		store, err := a.catalog.Load()
		if err != nil {
			return err
		}
		selected = store.FindScript(scriptReference)
		if selected == nil {
			return scriptNotFound(scriptReference)
		}
	}
	return a.updateProfileExtension(reference, func(profile *catalog.Profile) error {
		if selected == nil {
			profile.ScriptID = ""
			return nil
		}
		profile.ScriptID = selected.ID
		profile.ExtendType = catalog.ExtendTypeScript
		return nil
	})
}

func (a *App) updateScripts(update func(*catalog.Store) error) error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	if a.closed.Load() {
		return ErrClosed
	}
	if _, err := a.catalog.Update(update); err != nil {
		return err
	}
	if !a.running {
		return nil
	}
	return a.reloadLocked()
}

func scriptNotFound(reference string) error {
	return fmt.Errorf("script %q not found", reference)
}

func fetchScriptURL(address string) (string, error) {
	parsed, err := url.Parse(address)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", errors.New("script URL must be an http or https URL")
	}
	request, err := http.NewRequest(http.MethodGet, address, nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("User-Agent", "flclash-tui/0.1")
	client := &http.Client{Timeout: scriptFetchTime}
	response, err := client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("script URL returned %s", response.Status)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxScriptBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxScriptBytes {
		return "", fmt.Errorf("script is larger than %d KiB", maxScriptBytes>>10)
	}
	return string(data), nil
}

func applyScriptExtension(input *runtimecfg.Input, entry *catalog.Profile, store *catalog.Store) ([]runtimecfg.Issue, error) {
	if entry.ScriptID == "" {
		return []runtimecfg.Issue{{
			Section:  "extend",
			Severity: runtimecfg.SeverityWarning,
			Message:  "script extension is selected but no script is chosen; the profile is used without a script",
		}}, nil
	}
	selected := store.ScriptByID(entry.ScriptID)
	if selected == nil {
		return nil, fmt.Errorf("profile %q selects script %q, which does not exist", entry.Label, entry.ScriptID)
	}
	if strings.TrimSpace(selected.Content) == "" {
		return []runtimecfg.Issue{{
			Section:  "extend",
			Severity: runtimecfg.SeverityWarning,
			Message:  fmt.Sprintf("script %q is empty; the profile is used without a script", selected.Label),
		}}, nil
	}
	label := selected.Label
	content := selected.Content
	input.Transform = func(document map[string]any) (map[string]any, error) {
		result, err := script.Evaluate(context.Background(), content, document, func(level, message string) {
			logScriptConsole(label, level, message)
		})
		if err != nil {
			return nil, fmt.Errorf("script %q: %w", label, err)
		}
		return result, nil
	}
	return nil, nil
}

func logScriptConsole(label, level, message string) {
	entry := logrus.WithField("script", label)
	switch level {
	case "error":
		entry.Error(message)
	case "warn":
		entry.Warn(message)
	case "debug", "trace":
		entry.Debug(message)
	default:
		entry.Info(message)
	}
}
