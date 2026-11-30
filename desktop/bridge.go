package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/n2jsoft-public-org/airlock/internal/daemon"
	"github.com/n2jsoft-public-org/airlock/internal/environment"
	"github.com/n2jsoft-public-org/airlock/internal/i18n"
	"github.com/n2jsoft-public-org/airlock/internal/sessions"
)

const (
	// retryDelay is how long the bridge waits before reaching a daemon again; it doubles while
	// the daemon does not come up, up to maxRetryDelay.
	retryDelay    = 2 * time.Second
	maxRetryDelay = time.Minute
)

// view is what the window shows: the daemon's sessions and pending approvals.
type view struct {
	// Daemon is empty while connected, or says why the daemon cannot be reached.
	Daemon    string              `json:"daemon,omitempty"`
	Cards     []card              `json:"sessions"`
	Approvals []sessions.Approval `json:"approvals"`
}

// state is the bridge's copy of the daemon's sessions, logs included.
type state struct {
	daemon    string
	sessions  []sessions.Session
	approvals []sessions.Approval
}

// bridge follows the daemon as one of its dashboards and tells the app what changed.
type bridge struct {
	client *daemon.Client
	// connect returns a client of the daemon, starting it when none answers; nil and why when it
	// cannot.
	connect func(ctx context.Context) (*daemon.Client, error)
	// changed is called with a copy of the view after each change; requested, once per new approval;
	// lines, with the lines appended to a session's log, or its whole log when reset; rejected, when
	// a database rejected the password of a session.
	changed   func(view)
	requested func(sessions.Approval)
	lines     func(id sessions.ID, lines []sessions.LogLine, reset bool)
	rejected  func(ev *sessions.Event)
	// environments names the environment of each target, production included; the Settings screen
	// refreshes it.
	environments environment.Set
	state        state
	mu           sync.Mutex
}

// run follows the daemon until ctx ends, reconnecting whenever it goes away: connect starts it
// again when it stopped. A daemon that does not come up is tried again less and less often.
func (b *bridge) run(ctx context.Context) {
	delay := retryDelay
	for ctx.Err() == nil {
		client, err := b.connect(ctx)
		mismatch, mismatched := errors.AsType[*daemon.VersionMismatchError](err)
		switch {
		case client == nil:
			reason := i18n.T("desktop.daemon.none")
			if err != nil {
				reason = i18n.Localize(err)
			}
			b.setDaemon(reason)
			delay = min(delay*2, maxRetryDelay)
		case mismatched && client.Hello().Protocol != daemon.ProtocolVersion:
			b.setDaemon(i18n.Format("desktop.daemon.protocol", mismatch.Error()))
			logErr("close", client.Close())
			delay = maxRetryDelay
		default:
			// ponytail: a daemon of another release is followed when its protocol matches; ship the
			// desktop app with the CLI of the same version before relying on it.
			b.follow(ctx, client)
			logErr("close", client.Close())
			delay = retryDelay
		}
		select {
		case <-ctx.Done():
		case <-time.After(delay):
		}
	}
}

// follow mirrors the daemon's sessions until the connection ends, taking a new snapshot after a resync.
func (b *bridge) follow(ctx context.Context, client *daemon.Client) {
	for ctx.Err() == nil {
		subCtx, cancel := context.WithCancel(ctx)
		snapshot, events, err := client.Subscribe(subCtx)
		if err != nil {
			cancel()
			b.setDaemon(err.Error())
			return
		}
		b.reset(client, snapshot)
		resync := b.consume(events)
		cancel()
		if !resync {
			b.setDaemon("connection to the daemon lost")
			return
		}
	}
}

// consume applies events until the subscription ends; it reports whether it ended on a resync.
func (b *bridge) consume(events <-chan sessions.Event) bool {
	for ev := range events {
		switch ev.Kind {
		case sessions.EventResync:
			return true
		case sessions.EventClosed:
			return false
		}
		b.apply(&ev)
	}
	return false
}

func (b *bridge) reset(client *daemon.Client, snapshot sessions.Snapshot) {
	b.mu.Lock()
	b.client = client
	b.state = state{sessions: snapshot.Sessions, approvals: snapshot.Approvals}
	b.mu.Unlock()
	b.notify()
	for i := range snapshot.Approvals {
		b.requested(b.withEnvironment(&snapshot.Approvals[i]))
	}
}

func (b *bridge) apply(ev *sessions.Event) {
	b.mu.Lock()
	b.state.sessions = sessions.Apply(b.state.sessions, ev)
	b.state.approvals = sessions.ApplyApproval(b.state.approvals, ev)
	b.mu.Unlock()
	switch ev.Kind {
	case sessions.EventLines:
		b.lines(ev.ID, ev.Lines, false)
		return // the cards did not change: spare the window a redraw per line.
	case sessions.EventPasswordRejected:
		if b.rejected != nil {
			b.rejected(ev)
		}
	case sessions.EventAdded, sessions.EventReplaced:
		if ev.Session != nil {
			b.lines(ev.ID, ev.Session.Lines, true)
		}
	default:
	}
	b.notify()
	if ev.Kind == sessions.EventApprovalRequested && ev.Approval != nil {
		b.requested(b.withEnvironment(ev.Approval))
	}
}

func (b *bridge) setDaemon(reason string) {
	b.mu.Lock()
	b.client = nil
	b.state = state{daemon: reason}
	b.mu.Unlock()
	b.notify()
}

// setEnvironments replaces the environments the cards are flagged with, and redraws them.
func (b *bridge) setEnvironments(set environment.Set) {
	b.mu.Lock()
	b.environments = set
	b.mu.Unlock()
	b.notify()
}

// notify gives changed the view: the cards of the sessions, without their logs.
func (b *bridge) notify() {
	b.changed(b.snapshot())
}

func (b *bridge) snapshot() view {
	b.mu.Lock()
	defer b.mu.Unlock()
	v := view{Daemon: b.state.daemon, Approvals: make([]sessions.Approval, len(b.state.approvals))}
	for i := range b.state.approvals {
		v.Approvals[i] = b.withEnvironment(&b.state.approvals[i])
	}
	v.Cards = make([]card, len(b.state.sessions))
	for i := range b.state.sessions {
		v.Cards[i] = present(&b.state.sessions[i], b.environments)
	}
	return v
}

// logs returns the log of session id.
func (b *bridge) logs(id sessions.ID) []sessions.LogLine {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.state.sessions {
		if b.state.sessions[i].ID == id {
			return append([]sessions.LogLine{}, b.state.sessions[i].Lines...)
		}
	}
	return nil
}

// withEnvironment fills the environment of a's target in, as the terminal dashboard shows it.
func (b *bridge) withEnvironment(a *sessions.Approval) sessions.Approval {
	filled := *a
	env := sessions.ApprovalEnvironmentOf(b.environments, a)
	filled.Environment, filled.Production = env.Name, env.Production
	return filled
}

func (b *bridge) connected() *daemon.Client {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.client
}

// trayLabel sums the app up for the menu bar: the approvals waiting for an answer first, then the
// open sessions, PROD first when one is. Empty when there is nothing to show.
func trayLabel(list []card, pending int) string {
	open, prod := 0, 0
	for i := range list {
		if !list[i].Active {
			continue
		}
		open++
		if list[i].Prod {
			prod++
		}
	}
	var parts []string
	if pending > 0 {
		parts = append(parts, fmt.Sprintf("⏳ %d", pending))
	}
	switch {
	case prod > 0:
		parts = append(parts, fmt.Sprintf("PROD %d/%d", prod, open))
	case open > 0:
		parts = append(parts, strconv.Itoa(open))
	}
	return strings.Join(parts, " · ")
}

func logErr(what string, err error) {
	if err != nil {
		log.Printf("%s: %v", what, err)
	}
}
