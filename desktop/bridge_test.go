package main

import (
	"testing"

	"github.com/n2jsoft-public-org/airlock/internal/sessions"
)

func TestTrayLabel(t *testing.T) {
	tests := []struct {
		name    string
		want    string
		list    []card
		pending int
	}{
		{name: "none", want: ""},
		{name: "ended only", list: []card{{Prod: true}}, want: ""},
		{name: "non-prod", list: []card{{Active: true}, {Active: true}}, want: "2"},
		{name: "prod first", list: []card{{Active: true}, {Active: true, Prod: true}}, want: "PROD 1/2"},
		{name: "pending only", pending: 1, want: "⏳ 1"},
		{name: "pending then sessions", pending: 2, list: []card{{Active: true}}, want: "⏳ 2 · 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := trayLabel(tt.list, tt.pending); got != tt.want {
				t.Fatalf("trayLabel() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBridgeApply(t *testing.T) {
	var views []view
	var asked []sessions.Approval
	var logged []sessions.LogLine
	b := &bridge{
		changed:   func(v view) { views = append(views, v) },
		requested: func(a sessions.Approval) { asked = append(asked, a) },
		lines:     func(_ sessions.ID, l []sessions.LogLine, _ bool) { logged = append(logged, l...) },
	}
	b.reset(nil, sessions.Snapshot{Sessions: []sessions.Session{{ID: 1, Lines: []sessions.LogLine{{}}}}})

	b.apply(&sessions.Event{Kind: sessions.EventLines, ID: 1, Lines: []sessions.LogLine{{}}})
	if len(views) != 1 || len(logged) != 1 {
		t.Fatalf("a log line gave %d views and %d logged lines, want 1 and 1", len(views), len(logged))
	}
	b.apply(&sessions.Event{Kind: sessions.EventApprovalRequested, Approval: &sessions.Approval{ID: 7, Production: true}})
	if len(asked) != 1 || asked[0].ID != 7 {
		t.Fatalf("requested = %+v, want approval 7", asked)
	}
	last := views[len(views)-1]
	if len(last.Approvals) != 1 || len(last.Cards) != 1 {
		t.Fatalf("view = %+v, want one approval and one card", last)
	}
	if got := b.logs(1); len(got) != 2 {
		t.Fatalf("logs(1) = %d lines, want the 2 the bridge keeps", len(got))
	}
	b.apply(&sessions.Event{Kind: sessions.EventApprovalResolved, ApprovalID: 7})
	if got := views[len(views)-1].Approvals; len(got) != 0 {
		t.Fatalf("approvals after resolve = %+v, want none", got)
	}
}
