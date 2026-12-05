package app

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"core"
)

// A side-load is capped like a profile file.
const maxProviderSideLoadBytes = 16 << 20

func (a *App) Providers() ([]core.ExternalProvider, error) {
	return a.activeClient().Providers()
}

func (a *App) UpdateProvider(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("provider name is empty")
	}
	return a.activeClient().UpdateProvider(name)
}

func (a *App) SideLoadProvider(name string, data []byte) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("provider name is empty")
	}
	if len(data) == 0 {
		return errors.New("provider payload is empty")
	}
	if len(data) > maxProviderSideLoadBytes {
		return fmt.Errorf("provider payload is larger than %d MiB", maxProviderSideLoadBytes>>20)
	}
	return a.activeClient().SideLoadProvider(name, string(data))
}

func (a *App) SideLoadProviderFile(name, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return a.SideLoadProvider(name, data)
}

func (a *App) PreviewProvider(name string) (string, error) {
	provider, err := a.activeClient().Provider(name)
	if err != nil {
		return "", err
	}
	if provider == nil {
		return "", fmt.Errorf("provider %q not found", name)
	}
	if strings.TrimSpace(provider.Path) == "" {
		return "", fmt.Errorf("provider %q has no cache path", name)
	}
	if strings.EqualFold(provider.Type, "rule") {
		return a.activeClient().RuleSetDump(provider.Path)
	}
	data, err := os.ReadFile(provider.Path)
	if err != nil {
		return "", fmt.Errorf("read provider %q: %w", name, err)
	}
	if len(data) > maxProviderSideLoadBytes {
		return "", fmt.Errorf("provider %q is larger than %d MiB", name, maxProviderSideLoadBytes>>20)
	}
	return string(data), nil
}
