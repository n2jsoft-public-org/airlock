package main

import (
	"context"
	"errors"

	"github.com/n2jsoft-public-org/airlock/internal/cli"
	"github.com/n2jsoft-public-org/airlock/internal/daemon"
	"github.com/n2jsoft-public-org/airlock/internal/i18n"
	"github.com/n2jsoft-public-org/airlock/internal/sessions"
	"github.com/n2jsoft-public-org/airlock/internal/ui"
)

// API is what the window calls (Call.ByName("main.API.<Method>", ...)): the actions of the TUI's
// dashboard, run on the daemon as the TUI runs them. Commands needing a terminal run in term.
type API struct {
	bridge *bridge
	term   *terminal
	// copy puts text on the clipboard; it reports whether it could.
	copy func(text string) bool
	// wizard is told when a setting changes.
	wizard *Wizard
	// autostart starts the app at login; nil before the app exists.
	autostart autostarter
}

var (
	errNoDaemon  = i18n.NewError("desktop.err.no_daemon")
	errNoCopying = i18n.NewError("desktop.err.clipboard")
)

// loc gives the window err in the user's language: a daemon or runner error may be an i18n one.
func loc(err error) error {
	if err == nil {
		return nil
	}
	if fe, ok := errors.AsType[*fieldError](err); ok {
		return fe
	}
	return errors.New(i18n.Localize(err))
}

func (a *API) client() (*daemon.Client, error) {
	if c := a.bridge.connected(); c != nil {
		return c, nil
	}
	return nil, errNoDaemon
}

// Texts returns the words of the window in the user's language.
func (a *API) Texts() map[string]string { return texts() }

// Logs returns the log of session id; the window then follows the airlock:lines events.
func (a *API) Logs(id sessions.ID) []sessions.LogLine { return a.bridge.logs(id) }

// Answer allows or denies approval id; an allowed opening signs in through the window's terminal.
// forSession also allows the next writes of a write's session.
func (a *API) Answer(ctx context.Context, id sessions.ApprovalID, approve, forSession bool) error {
	c, err := a.client()
	if err != nil {
		return err
	}
	answer := sessions.Deny
	switch {
	case approve && forSession:
		answer = sessions.AllowSession
	case approve:
		answer = sessions.Allow
	}
	return loc(c.ResolveApproval(ctx, id, answer, a.term.Run))
}

// Stop stops a running session.
func (a *API) Stop(ctx context.Context, id sessions.ID) error {
	c, err := a.client()
	if err != nil {
		return err
	}
	return loc(c.Stop(ctx, id))
}

// Remove closes an ended session.
func (a *API) Remove(ctx context.Context, id sessions.ID) error {
	c, err := a.client()
	if err != nil {
		return err
	}
	return loc(c.Remove(ctx, id))
}

// Restart prepares an ended session again.
func (a *API) Restart(ctx context.Context, id sessions.ID) error {
	c, err := a.client()
	if err != nil {
		return err
	}
	return loc(c.Restart(ctx, id, a.term.Run))
}

// SignInAWS signs the AWS profile of a running session in again.
func (a *API) SignInAWS(ctx context.Context, id sessions.ID) error {
	c, err := a.client()
	if err != nil {
		return err
	}
	return loc(c.SignInAWS(ctx, id, a.term.Run))
}

// ChooseSignIn checks the sign-in candidate index of session id.
func (a *API) ChooseSignIn(ctx context.Context, id sessions.ID, index int) error {
	c, err := a.client()
	if err != nil {
		return err
	}
	return loc(c.ChooseSignIn(ctx, id, index))
}

// SkipSignIn leaves the sign-in of session id unchecked.
func (a *API) SkipSignIn(ctx context.Context, id sessions.ID) error {
	c, err := a.client()
	if err != nil {
		return err
	}
	return loc(c.SkipSignIn(ctx, id))
}

// RetrySignIn finds the credentials of session id again.
func (a *API) RetrySignIn(ctx context.Context, id sessions.ID) error {
	c, err := a.client()
	if err != nil {
		return err
	}
	return loc(c.RetrySignIn(ctx, id))
}

// Credentials reads the credentials of session id, password included, for the password dialog.
func (a *API) Credentials(ctx context.Context, id sessions.ID) ([]Credential, error) {
	c, err := a.client()
	if err != nil {
		return nil, err
	}
	creds, err := c.Credentials(ctx, id)
	return presentCredentials(creds), loc(err)
}

// Copy puts text on the clipboard.
func (a *API) Copy(text string) error {
	if !a.copy(text) {
		return errNoCopying
	}
	return nil
}

// TermInput types line in the running sign-in command.
func (a *API) TermInput(line string) error { return loc(a.term.Input(line)) }

// TermCancel stops the running sign-in command.
func (a *API) TermCancel() { a.term.Cancel() }

// StopAllSummary says what stopping every session does, as the TUI's quit dialog does.
func (a *API) StopAllSummary() string {
	a.bridge.mu.Lock()
	defer a.bridge.mu.Unlock()
	active, tunnels := 0, 0
	for i := range a.bridge.state.sessions {
		if s := &a.bridge.state.sessions[i]; s.Active() {
			active++
			if !s.NoTunnel() {
				tunnels++
			}
		}
	}
	switch {
	case tunnels == 0:
		return i18n.Format("ui.session.stop_sessions", i18n.Plural(active, "ui.count.active_session"))
	case active == 1:
		return i18n.T("ui.ssm_session_view.this_stops_1_active")
	case tunnels == active:
		return i18n.Format("ui.session.stop_sessions_ports", i18n.Plural(active, "ui.count.active_session"))
	default:
		return i18n.Format("ui.session.stop_sessions_tunnels", i18n.Plural(active, "ui.count.active_session"))
	}
}

// StopAll stops every session, then the daemon (the TUI's Q in a daemon view).
func (a *API) StopAll(ctx context.Context) error {
	c, err := a.client()
	if err != nil {
		return err
	}
	return loc(c.StopDaemon(ctx))
}

// SettingsPage is the Settings screen, with the regions its region settings offer.
type SettingsPage struct {
	Regions []ui.Region `json:"regions"`
	ui.SettingsScreen
}

// Settings returns the Settings screen of config.json.
func (a *API) Settings(ctx context.Context) (SettingsPage, error) {
	store, err := cli.NewSettingsStore(ctx)
	if err != nil {
		return SettingsPage{}, loc(err)
	}
	snapshot, err := store.Snapshot()
	if err != nil {
		return SettingsPage{}, loc(err)
	}
	screen := ui.DescribeSettings(&snapshot)
	screen.Sections = withAppSection(screen.Sections, a.startsAtLogin())
	return SettingsPage{SettingsScreen: screen, Regions: ui.AWSRegions()}, nil
}

// ValidateSetting reports why value is not valid for key; empty when it is.
func (a *API) ValidateSetting(ctx context.Context, key, value string) string {
	if key == startAtLoginKey {
		return "" // a toggle: true or false only
	}
	store, err := cli.NewSettingsStore(ctx)
	if err == nil {
		err = store.Validate(key, value)
	}
	if err != nil {
		return i18n.Localize(err)
	}
	return ""
}

// SetSetting writes value for key; it reports whether the window must reload (its language changed).
func (a *API) SetSetting(ctx context.Context, key, value string) (bool, error) {
	if key == startAtLoginKey {
		return false, loc(a.setStartAtLogin(value == "true"))
	}
	store, err := cli.NewSettingsStore(ctx)
	if err == nil {
		err = store.Set(key, value)
	}
	if err != nil {
		return false, loc(err)
	}
	return a.applied(ctx, key), nil
}

// UnsetSetting removes key from config.json, so that its default applies again.
func (a *API) UnsetSetting(ctx context.Context, key string) (bool, error) {
	store, err := cli.NewSettingsStore(ctx)
	if err == nil {
		err = store.Unset(key)
	}
	if err != nil {
		return false, loc(err)
	}
	return a.applied(ctx, key), nil
}

// applied takes a changed setting into account: the environments of the cards, the wizard's
// settings, the language. It reports whether the language changed.
func (a *API) applied(ctx context.Context, key string) bool {
	a.wizard.reset()
	a.bridge.setEnvironments(cli.EnvironmentSet(ctx))
	if key != "language" {
		return false
	}
	cli.UseLanguage()
	a.bridge.notify()
	return true
}
