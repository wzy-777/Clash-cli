package daemonclient

import (
	"github.com/chen08209/flclash-tui/internal/app"
	"github.com/chen08209/flclash-tui/internal/catalog"
	"github.com/chen08209/flclash-tui/internal/control"
)

func (a *App) Scripts() ([]catalog.Script, error) {
	var scripts []catalog.Script
	err := a.client.Call(control.MethodScriptsList, nil, &scripts)
	if scripts == nil {
		scripts = []catalog.Script{}
	}
	return scripts, err
}

func (a *App) AddScript(request app.ScriptRequest) (catalog.Script, error) {
	var script catalog.Script
	err := a.client.Call(control.MethodScriptsAdd, map[string]string{
		"label":   request.Label,
		"content": request.Content,
		"url":     request.URL,
	}, &script)
	return script, err
}

func (a *App) UpdateScript(reference string, request app.ScriptRequest) (catalog.Script, error) {
	var script catalog.Script
	err := a.client.Call(control.MethodScriptsUpdate, map[string]string{
		"name":    reference,
		"label":   request.Label,
		"content": request.Content,
		"url":     request.URL,
	}, &script)
	return script, err
}

func (a *App) FetchScript(reference string) (catalog.Script, error) {
	var script catalog.Script
	err := a.client.Call(control.MethodScriptsFetch, map[string]string{"name": reference}, &script)
	return script, err
}

func (a *App) DeleteScript(reference string) error {
	return a.callStatus(control.MethodScriptsDelete, map[string]any{
		"name": reference,
		"yes":  true,
	})
}

func (a *App) SetProfileScript(name, script string) error {
	return a.callStatus(control.MethodProfilesScriptSet, map[string]string{
		"name":   name,
		"script": script,
	})
}
