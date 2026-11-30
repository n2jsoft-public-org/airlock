package gateway

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/n2jsoft-public-org/airlock/internal/dbmcp"
	"github.com/n2jsoft-public-org/airlock/internal/sessions"
	"github.com/n2jsoft-public-org/airlock/internal/sessions/sessionstest"
)

// With agent.approveWrites each, every write asks a dashboard: denied, it does not run; allowed
// once, the next one asks again; allowed for the session, the next ones run without asking.
func TestRelayApprovesEachWrite(t *testing.T) {
	runner := sessionstest.NewRunner()
	m, _ := newTestManager(t, runner)
	m.ViewsChanged(1)
	_, events, err := m.Subscribe(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	q := &fakeQuerier{}
	id := openDirect(t, m, runner, "billing", dbmcp.NewServer(&dbmcp.ServerConfig{Name: "airlock-billing", Target: "billing", AllowWrites: true}, q), true, "")
	_, cs := relayServer(t, m, &Settings{AgentWrites: true, ApproveEachWrite: true})

	// write calls db_execute with sql and answers its approval with answer; it returns the call's
	// result.
	write := func(sql string, answer sessions.Answer) (string, bool) {
		t.Helper()
		type result struct {
			text    string
			isError bool
		}
		done := make(chan result, 1)
		go func() {
			text, isError := callTool(t, cs, "db_execute", map[string]any{"session": int(id), "sql": sql, "reason": "fix the totals"})
			done <- result{text, isError}
		}()
		ev := sessionstest.Wait(t, events, func(ev sessions.Event) bool { return ev.Kind == sessions.EventApprovalRequested })
		if a := ev.Approval; a.Kind != sessions.ApprovalWrite || a.Tool != "db_execute" || a.Detail != sql || a.Session != id ||
			a.Target != "billing" || a.Reason != "fix the totals" || !a.Writes {
			t.Fatalf("approval = %+v", a)
		}
		if rerr := m.ResolveApproval(context.Background(), ev.Approval.ID, answer, nil); rerr != nil {
			t.Fatal(rerr)
		}
		r := <-done
		return r.text, r.isError
	}

	if text, isError := write("delete from a", sessions.Deny); !isError || !strings.Contains(text, "denied") {
		t.Fatalf("denied write = %q (error %v)", text, isError)
	}
	if got := q.executed(); len(got) != 0 {
		t.Fatalf("a denied write ran: %v", got)
	}
	if text, isError := write("delete from b", sessions.Allow); isError {
		t.Fatalf("write allowed once = %q", text)
	}
	if text, isError := write("delete from c", sessions.AllowSession); isError {
		t.Fatalf("write allowed for the session = %q", text)
	}
	// Allowed for the session: no more approval.
	if text, isError := callTool(t, cs, "db_execute", map[string]any{"session": int(id), "sql": "delete from d"}); isError {
		t.Fatalf("write after allow for the session = %q", text)
	}
	if got := q.executed(); !slices.Equal(got, []string{"delete from b", "delete from c", "delete from d"}) {
		t.Fatalf("executed = %v", got)
	}
}

// With agent.approveWrites each, no dashboard means no write; a read needs no approval.
func TestRelayEachWriteNeedsADashboard(t *testing.T) {
	runner := sessionstest.NewRunner()
	m, _ := newTestManager(t, runner)
	q := &fakeQuerier{}
	id := openDirect(t, m, runner, "billing", dbmcp.NewServer(&dbmcp.ServerConfig{Name: "airlock-billing", Target: "billing", AllowWrites: true}, q), true, "")
	_, cs := relayServer(t, m, &Settings{AgentWrites: true, ApproveEachWrite: true})
	if text, isError := callTool(t, cs, "db_execute", map[string]any{"session": int(id), "sql": "delete from t"}); !isError || !strings.Contains(text, "no airlock dashboard") {
		t.Fatalf("write without a dashboard = %q (error %v)", text, isError)
	}
	if got := q.executed(); len(got) != 0 {
		t.Fatalf("executed = %v", got)
	}
	if text, isError := callTool(t, cs, "db_list_databases", map[string]any{"session": int(id)}); isError {
		t.Fatalf("a read asked for an approval: %q", text)
	}
}

// With agent.approveWrites each, an opening with writes follows agent.autoConnect like a read-only
// one: its writes are approved one by one.
func TestDecideEachWriteOpensLikeARead(t *testing.T) {
	s := &Settings{AgentWrites: true, ApproveEachWrite: true, AutoConnect: AutoConnectAll}
	if d := Decide(true, s, false, 1); d.Verdict != Auto {
		t.Fatalf("Decide = %+v, want Auto", d)
	}
	s.ApproveEachWrite = false
	if d := Decide(true, s, false, 1); d.Verdict != Prompt {
		t.Fatalf("Decide = %+v, want Prompt", d)
	}
}
