package main

import (
	"slices"

	"github.com/n2jsoft-public-org/airlock/internal/i18n"
	"github.com/n2jsoft-public-org/airlock/internal/ui"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	// startAtLoginKey is the Settings row of the app's start at login: the OS keeps it, not config.json.
	startAtLoginKey = "app.start_at_login"
	// hiddenFlag starts the app with its window hidden: the start at login passes it.
	hiddenFlag = "--hidden"
)

// autostarter registers the app to start at login (newAutostarter).
type autostarter interface {
	EnableWithOptions(opts application.AutostartOptions) error
	Disable() error
	IsEnabled() (bool, error)
}

// withAppSection puts the app's own options first: the language, moved from its section, and the
// start at login.
func withAppSection(groups []ui.SettingsGroup, startAtLogin bool) []ui.SettingsGroup {
	app := ui.SettingsGroup{ID: "app", Title: i18n.T("desktop.settings.app")}
	for i := range groups {
		if pos := slices.IndexFunc(groups[i].Rows, func(r ui.SettingsRow) bool { return r.Name == "language" }); pos >= 0 {
			app.Rows = append(app.Rows, groups[i].Rows[pos])
			groups[i].Rows = slices.Delete(groups[i].Rows, pos, pos+1)
		}
	}
	groups = slices.DeleteFunc(groups, func(g ui.SettingsGroup) bool { return len(g.Rows) == 0 })
	value, summary := "false", i18n.T("ui.settings.off")
	if startAtLogin {
		value, summary = "true", i18n.T("ui.settings.on")
	}
	app.Rows = append(app.Rows, ui.SettingsRow{
		Name: startAtLoginKey, Label: i18n.T("desktop.settings.start_at_login"),
		Description: i18n.T("desktop.settings.start_at_login_help"), Value: value, Summary: summary,
		Source: i18n.T("desktop.settings.source_os"), Kind: "toggle",
	})
	return append([]ui.SettingsGroup{app}, groups...)
}

// startsAtLogin reports whether the app starts at login; unknown counts as no.
func (a *API) startsAtLogin() bool {
	if a.autostart == nil {
		return false
	}
	on, err := a.autostart.IsEnabled()
	logErr("autostart", err)
	return on && err == nil
}

// setStartAtLogin registers the app to start at login, its window hidden, or removes it.
func (a *API) setStartAtLogin(on bool) error {
	if a.autostart == nil {
		return nil
	}
	if on {
		return a.autostart.EnableWithOptions(application.AutostartOptions{Arguments: []string{hiddenFlag}})
	}
	return a.autostart.Disable()
}
