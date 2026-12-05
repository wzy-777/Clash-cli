package app

import "github.com/chen08209/flclash-tui/internal/catalog"

func (a *App) RenameProxy(from, to string) error {
	_, err := a.catalog.Update(func(store *catalog.Store) error {
		return store.RenameProxy(from, to)
	})
	return err
}

func (a *App) RenameGroup(profileReference, from, to string) error {
	profile, ok := a.FindProfile(profileReference)
	if !ok {
		return profileNotFound(profileReference)
	}
	_, err := a.catalog.Update(func(store *catalog.Store) error {
		return store.RenameGroup(profile.ID, from, to)
	})
	return err
}

func (a *App) RenameRuleProvider(from, to string) error {
	_, err := a.catalog.Update(func(store *catalog.Store) error {
		return store.RenameRuleProvider(from, to)
	})
	return err
}

func (a *App) RenameProxyProvider(from, to string) error {
	_, err := a.catalog.Update(func(store *catalog.Store) error {
		return store.RenameProxyProvider(from, to)
	})
	return err
}
