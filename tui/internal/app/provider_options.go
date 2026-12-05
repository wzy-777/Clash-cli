package app

import (
	"errors"
	"fmt"
	"strings"

	"github.com/chen08209/flclash-tui/internal/catalog"
)

func (a *App) ProfileProviderOptions(name string) (map[string]catalog.ProxyProviderOptions, error) {
	overrides, err := a.ProfileOverrides(name)
	if err != nil {
		return nil, err
	}
	options := overrides.ProxyProviders
	if options == nil {
		options = map[string]catalog.ProxyProviderOptions{}
	}
	return options, nil
}

func (a *App) SetProfileProviderOption(name, provider, field string, value any) error {
	provider = strings.TrimSpace(provider)
	if provider == "" {
		return errors.New("proxy provider label is empty")
	}
	_, err := a.updateCatalog(func(store *catalog.Store) error {
		entry := findCatalogProfile(store, name)
		if entry == nil {
			return profileNotFound(name)
		}
		if entry.Overrides.ProxyProviders == nil {
			entry.Overrides.ProxyProviders = map[string]catalog.ProxyProviderOptions{}
		}
		options := entry.Overrides.ProxyProviders[provider]
		if err := applyProviderOption(&options, field, value); err != nil {
			return err
		}
		entry.Overrides.ProxyProviders[provider] = options
		return catalogValidationError(store)
	})
	return err
}

func (a *App) UnsetProfileProviderOption(name, provider, field string) error {
	provider = strings.TrimSpace(provider)
	_, err := a.updateCatalog(func(store *catalog.Store) error {
		entry := findCatalogProfile(store, name)
		if entry == nil {
			return profileNotFound(name)
		}
		options, ok := entry.Overrides.ProxyProviders[provider]
		if !ok {
			return nil
		}
		if err := applyProviderOption(&options, field, nil); err != nil {
			return err
		}
		entry.Overrides.ProxyProviders[provider] = options
		return nil
	})
	return err
}

func applyProviderOption(options *catalog.ProxyProviderOptions, field string, value any) error {
	stringValue := func() (string, error) {
		if value == nil {
			return "", nil
		}
		text, ok := value.(string)
		if !ok {
			return "", fmt.Errorf("%s must be a string", field)
		}
		return text, nil
	}
	intValue := func() (*int, error) {
		if value == nil {
			return nil, nil
		}
		number, ok := value.(int)
		if !ok || number < 0 {
			return nil, fmt.Errorf("%s must be a non-negative integer", field)
		}
		return &number, nil
	}
	boolValue := func() (*bool, error) {
		if value == nil {
			return nil, nil
		}
		flag, ok := value.(bool)
		if !ok {
			return nil, fmt.Errorf("%s must be a boolean", field)
		}
		return &flag, nil
	}
	switch field {
	case "filter":
		text, err := stringValue()
		if err != nil {
			return err
		}
		options.Filter = text
	case "exclude-filter":
		text, err := stringValue()
		if err != nil {
			return err
		}
		options.ExcludeFilter = text
	case "health-check.url":
		text, err := stringValue()
		if err != nil {
			return err
		}
		options.HealthCheck.URL = text
	case "health-check.expected-status":
		text, err := stringValue()
		if err != nil {
			return err
		}
		options.HealthCheck.ExpectedStatus = text
	case "health-check.interval":
		number, err := intValue()
		if err != nil {
			return err
		}
		options.HealthCheck.Interval = number
	case "health-check.timeout":
		number, err := intValue()
		if err != nil {
			return err
		}
		options.HealthCheck.Timeout = number
	case "health-check.lazy":
		flag, err := boolValue()
		if err != nil {
			return err
		}
		options.HealthCheck.Lazy = flag
	case "override.additional-prefix":
		text, err := stringValue()
		if err != nil {
			return err
		}
		options.Override.AdditionalPrefix = text
	case "override.additional-suffix":
		text, err := stringValue()
		if err != nil {
			return err
		}
		options.Override.AdditionalSuffix = text
	case "override.udp":
		flag, err := boolValue()
		if err != nil {
			return err
		}
		options.Override.UDP = flag
	case "override.skip-cert-verify":
		flag, err := boolValue()
		if err != nil {
			return err
		}
		options.Override.SkipCertVerify = flag
	case "override.ip-version":
		text, err := stringValue()
		if err != nil {
			return err
		}
		options.Override.IPVersion = text
	default:
		return fmt.Errorf("unknown proxy provider option %q", field)
	}
	return nil
}
