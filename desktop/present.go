package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/n2jsoft-public-org/airlock/internal/environment"
	"github.com/n2jsoft-public-org/airlock/internal/i18n"
	"github.com/n2jsoft-public-org/airlock/internal/jumphost"
	"github.com/n2jsoft-public-org/airlock/internal/mcpserve"
	"github.com/n2jsoft-public-org/airlock/internal/sessions"
	"github.com/n2jsoft-public-org/airlock/internal/ui"
)

// The presenter turns a session into what the window shows, with the TUI's own words (its i18n
// keys): the window only lays it out.

// card is a session as the window shows it: in the list, and in the details when selected.
type card struct {
	StartedAt time.Time     `json:"startedAt"`
	EndedAt   time.Time     `json:"endedAt"`
	SignIn    *signInChoice `json:"signIn,omitempty"`
	Target    string        `json:"target"`
	Kind      string        `json:"kind"`
	Env       string        `json:"env,omitempty"`
	Agent     string        `json:"agent,omitempty"`
	Status    string        `json:"status"`
	Tone      string        `json:"tone"`
	Address   string        `json:"address,omitempty"`
	Origin    string        `json:"origin"`
	// Queries are the most recent MCP calls, oldest first; MCPTotal counts them all, and the calls
	// are logged in MCPLogDir.
	MCPLogDir  string      `json:"mcpLogDir,omitempty"`
	Queries    []query     `json:"queries,omitempty"`
	Fields     []field     `json:"fields"`
	Copies     []copyItem  `json:"copies"`
	ID         sessions.ID `json:"id"`
	MCPTotal   int         `json:"mcpTotal"`
	ReconnectS int         `json:"reconnectIn,omitempty"`
	Actions    actions     `json:"actions"`
	Prod       bool        `json:"prod,omitempty"`
	Writes     bool        `json:"writes,omitempty"`
	Active     bool        `json:"active"`
	// Choosing tells that the session waits for the choice of its database credentials.
	Choosing bool `json:"choosing,omitempty"`
	HasMCP   bool `json:"hasMcp,omitempty"`
}

// field is a row of the details: Action names the button it offers (password, signin).
type field struct {
	Label  string `json:"label"`
	Value  string `json:"value"`
	Tone   string `json:"tone,omitempty"`
	Action string `json:"action,omitempty"`
	Mono   bool   `json:"mono,omitempty"`
}

// actions are what the TUI's footer offers for the session.
type actions struct {
	Stop      bool `json:"stop,omitempty"`
	Restart   bool `json:"restart,omitempty"`
	Remove    bool `json:"remove,omitempty"`
	SignInAWS bool `json:"signInAws,omitempty"`
	Password  bool `json:"password,omitempty"`
	SignIn    bool `json:"signIn,omitempty"`
}

type copyItem struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// signInChoice is the TUI's sign-in dialog: the candidates, each tried in vain or not.
type signInChoice struct {
	Candidates []candidate `json:"candidates"`
}

type candidate struct {
	Label  string `json:"label"`
	Failed string `json:"failed,omitempty"`
	Index  int    `json:"index"`
}

// present describes s, its environment from set.
func present(s *sessions.Session, set environment.Set) card {
	env := sessions.EnvironmentOf(set, s)
	c := card{
		ID: s.ID, Target: s.Target, Kind: s.ResourceType, Env: env.Name, Prod: env.Production,
		Writes: s.MCPWrites(), Agent: s.OpenedBy, Address: s.Address(), Origin: origin(s),
		StartedAt: s.StartedAt, EndedAt: s.EndedAt, Active: s.Active(), HasMCP: s.MCP != nil,
		Fields: details(s), Copies: copies(s),
	}
	c.Status, c.Tone = status(s)
	c.Choosing = s.SignIn.State == sessions.SignInChoosing
	if s.ReconnectPending() && !s.Reconnecting {
		c.ReconnectS = int(math.Ceil(time.Until(s.ReconnectAt).Seconds()))
	}
	if s.MCP != nil {
		c.MCPTotal, c.MCPLogDir = s.MCP.Total, s.MCP.LogDir
		for i := range s.MCP.Events {
			c.Queries = append(c.Queries, presentQuery(&s.MCP.Events[i]))
		}
	}
	switch {
	case s.Active() && s.AWSSignInExpired:
		c.Actions.SignInAWS, c.Actions.Stop = true, true
	case s.Active():
		c.Actions.Stop = true
	default:
		c.Actions.Restart, c.Actions.Remove = true, true
	}
	c.Actions.Password = s.HasCredentials
	if canRetrySignIn(s) {
		switch s.SignIn.State {
		case sessions.SignInChoosing, sessions.SignInSkipped, sessions.SignInFailed:
			c.Actions.SignIn = true
		default:
		}
	}
	if s.SignIn.State == sessions.SignInChoosing || c.Actions.SignIn {
		c.SignIn = &signInChoice{}
		for i := range s.SignIn.Candidates {
			cand := &s.SignIn.Candidates[i]
			key := sessions.CandidateKey(cand)
			failed := s.SignIn.LocalFailed[key]
			if failed == "" {
				failed = s.SignIn.Failed[key]
			}
			c.SignIn.Candidates = append(c.SignIn.Candidates, candidate{Index: i, Label: cand.Label, Failed: failed})
		}
	}
	return c
}

// status is the TUI's status of s (ssmModel.status), with the tone of its color.
func status(s *sessions.Session) (label, tone string) {
	switch s.State {
	case sessions.StateRunning:
		if s.AWSSignInExpired {
			return i18n.T("ui.ssm_session_view.aws_sign_in_expired"), "busy"
		}
		if s.Ready {
			return i18n.T("ui.ssm_session_view.ready_2"), "ok"
		}
		return i18n.T("ui.ssm_session_view.connecting"), "busy"
	case sessions.StateStarting:
		return i18n.T("ui.ssm_session_view.starting"), "busy"
	case sessions.StateStopping:
		return i18n.T("ui.ssm_session_view.stopping"), "busy"
	default:
		switch {
		case s.Reconnecting:
			return i18n.T("ui.ssm_reconnect.reconnecting"), "busy"
		case s.ReconnectPending():
			return i18n.Format("ui.ssm_reconnect.retry_in_ds", int(math.Ceil(time.Until(s.ReconnectAt).Seconds()))), "busy"
		case s.StopRequested:
			return i18n.T("ui.ssm_session_view.stopped"), "off"
		case s.Err != "":
			return i18n.T("ui.ssm_session_view.failed"), "bad"
		default:
			return i18n.T("ui.ssm_session_view.closed"), "off"
		}
	}
}

// origin says how s is reached: its AWS profile and region, or its kind for a direct database.
func origin(s *sessions.Session) string {
	if s.Direct() {
		return s.ResourceType
	}
	return s.Profile + " · " + s.Region
}

// details are the rows of the TUI's details panel (ssmModel.renderDetails), uptime aside: the
// window counts it itself.
func details(s *sessions.Session) []field {
	remote := strings.TrimSpace(s.Details.ConnectedServer)
	if remote == "" {
		remote = "n/a"
	}
	var rows []field
	if s.NoTunnel() {
		rows = append(rows, field{Label: i18n.T("ui.direct_review.server"), Value: remote, Mono: true})
		if !s.Direct() {
			rows = append(rows, field{Label: i18n.T("ui.jumphost_flow_view.aws"), Value: s.Profile + " · " + s.Region})
		}
	} else {
		rows = append(rows,
			field{Label: i18n.T("ui.ssm_session_view.local"), Value: fmt.Sprintf("localhost:%d", s.LocalPort), Mono: true},
			field{Label: i18n.T("ui.ssm_session_view.remote"), Value: remote, Mono: true},
			field{Label: i18n.T("ui.jumphost_flow_view.aws"), Value: s.Profile + " · " + s.Region},
		)
	}
	if s.Connections > 0 {
		rows = append(rows, field{Label: i18n.T("desktop.connections"), Value: i18n.Plural(s.Connections, "ui.count.connection")})
	}
	if auth := strings.TrimSpace(s.Details.Auth); auth != "" {
		row := field{Label: i18n.T("ui.ssm_session_view.auth"), Value: auth}
		if s.HasCredentials {
			row.Action = "password"
		}
		rows = append(rows, row)
	}
	if row, ok := signInRow(s); ok {
		rows = append(rows, row)
	}
	if ide := strings.TrimSpace(s.Details.IDEDataSource); ide != "" {
		rows = append(rows, field{Label: i18n.T("ui.ssm_session_view.ide"), Value: ide})
	}
	if mcp := strings.TrimSpace(s.Details.MCP); mcp != "" {
		rows = append(rows, field{Label: i18n.T("ui.jumphost_flow_view.mcp"), Value: mcp, Mono: true})
	}
	if kubeconfig := strings.TrimSpace(s.Details.Kubeconfig); kubeconfig != "" {
		rows = append(rows, field{Label: i18n.T("ui.ssm_session_view.kube"), Value: "KUBECONFIG=" + shortenHome(kubeconfig), Mono: true})
	}
	if s.Err != "" && !s.StopRequested {
		rows = append(rows, field{Label: i18n.T("ui.ssm_session_view.error"), Value: shown(s.LocalErr, s.Err), Tone: "bad"})
	}
	return rows
}

// signInRow is the TUI's Sign-in row (ssmModel.signInStatus); ok is false when s has none.
func signInRow(s *sessions.Session) (row field, ok bool) {
	if !s.HasSignIn {
		return field{}, false
	}
	row = field{Label: i18n.T("ui.jumphost_flow_view.sign_in")}
	if canRetrySignIn(s) {
		row.Action = "signin"
	}
	switch s.SignIn.State {
	case sessions.SignInListing, sessions.SignInChecking:
		row.Value, row.Tone, row.Action = strings.TrimSpace(i18n.T("ui.signin.checking")), "busy", ""
	case sessions.SignInChoosing:
		row.Value, row.Tone = i18n.T("ui.hint.choose_credentials"), "busy"
	case sessions.SignInSkipped:
		row.Value, row.Tone = i18n.T("ui.hint.not_checked"), "off"
	case sessions.SignInDone:
		row.Value, row.Tone, row.Action = i18n.Format("ui.signin.signed_in_as", s.SignIn.User), "ok", ""
	case sessions.SignInFailed:
		row.Value, row.Tone = shown(s.SignIn.LocalErr, s.SignIn.Err), "bad"
	default:
		row.Tone, row.Action = "off", ""
		row.Value = i18n.T("ui.ssm_signin.once_tunnel_is_ready")
		if !s.Active() {
			row.Value = i18n.T("ui.hint.not_checked")
		}
	}
	return row, true
}

// canRetrySignIn is the TUI's rule: the sign-in of a ready, running session can be chosen again.
func canRetrySignIn(s *sessions.Session) bool {
	return s.HasSignIn && s.Ready && s.Active()
}

// copies are the entries of the TUI's copy menu (ssm_copy.go copyItems).
func copies(s *sessions.Session) []copyItem {
	var items []copyItem
	add := func(label, value string) {
		if value = strings.TrimSpace(value); value != "" {
			items = append(items, copyItem{Label: label, Value: value})
		}
	}
	d := s.Details
	if s.NoTunnel() {
		add(i18n.T("ui.ssm_copy.server_address"), d.ConnectedServer)
		add(i18n.T("ui.jumphost_flow_view.user"), directUser(s))
	} else {
		add(i18n.T("ui.ssm_copy.local_address"), fmt.Sprintf("localhost:%d", s.LocalPort))
	}
	add(i18n.T("ui.ssm_copy.iam_token_command"), d.TokenCommand)
	add(i18n.T("ui.ssm_copy.reconnect_command"), d.RestartCommand)
	if d.Kubeconfig != "" {
		add(i18n.T("ui.ssm_copy.kubeconfig_export"), "export KUBECONFIG="+d.Kubeconfig)
	}
	if s.MCP != nil && len(s.MCP.Events) > 0 {
		add(i18n.T("ui.ssm_copy.last_mcp_call"), s.MCP.Events[len(s.MCP.Events)-1].Detail())
	}
	return items
}

// directUser is the user of a direct database session, as the TUI copies it.
func directUser(s *sessions.Session) string {
	if user := strings.TrimSpace(s.Options.DBUser); user != "" {
		return user
	}
	return s.SignIn.User
}

// shortenHome writes path under the home directory as ~/..., which shells expand back.
func shortenHome(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	if rel, err := filepath.Rel(home, path); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
		return "~/" + filepath.ToSlash(rel)
	}
	return path
}

// shown is the error text a person reads: the localized one when there is one.
func shown(local, english string) string {
	if local != "" {
		return local
	}
	return english
}

// Credential is a row of the TUI's password dialog.
type Credential struct {
	Label    string `json:"label,omitempty"`
	User     string `json:"user"`
	Password string `json:"password"`
}

func presentCredentials(list []jumphost.DBCredentials) []Credential {
	out := make([]Credential, 0, len(list))
	for _, c := range list {
		out = append(out, Credential{Label: c.Label(), User: c.User, Password: c.Password})
	}
	return out
}

// query is an MCP call as the TUI's MCP calls panel shows it.
type query struct {
	Time     time.Time `json:"time"`
	Tool     string    `json:"tool"`
	Subject  string    `json:"subject"`
	Summary  string    `json:"summary"`
	Detail   string    `json:"detail,omitempty"`
	Error    string    `json:"error,omitempty"`
	LogError string    `json:"logError,omitempty"`
}

func presentQuery(e *mcpserve.ToolEvent) query {
	return query{
		Time: e.Time, Tool: e.Tool, Subject: ui.QuerySubject(e), Summary: ui.QuerySummary(e),
		Detail: e.Detail(), Error: e.Error, LogError: e.LogError,
	}
}

// rejectedPassword is a database's refusal of a session's password: the window opens the review of
// Name again, its password empty, as the TUI's askDirectPasswordAgain does.
type rejectedPassword struct {
	Name   string      `json:"name"`
	Kind   string      `json:"kind"`
	Reason string      `json:"reason"`
	ID     sessions.ID `json:"id"`
}

func rejection(b *bridge, ev *sessions.Event) rejectedPassword {
	r := rejectedPassword{ID: ev.ID, Name: ev.Name, Reason: i18n.Format("ui.signin.db_rejected", ev.User)}
	b.mu.Lock()
	for i := range b.state.sessions {
		if b.state.sessions[i].ID == ev.ID {
			r.Kind = b.state.sessions[i].ResourceType
		}
	}
	b.mu.Unlock()
	if r.Kind == sessions.DockerCacheResourceType {
		r.Reason = i18n.Format("ui.signin.cache_rejected", ev.User)
	}
	return r
}
