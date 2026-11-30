package gateway

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/n2jsoft-public-org/airlock/internal/sessions"
)

// maxDetail caps, in bytes, what a write shows the person approving it.
const maxDetail = 8 << 10

// approveWrite asks the dashboards to allow the write call of tool to session id
// (agent.approveWrites each): "" allows it, else it is why the write is refused. A session whose
// writes the user allowed for the session is not asked again.
func (r *relay) approveWrite(ctx context.Context, req *mcp.CallToolRequest, tool string, id sessions.ID, args map[string]any, reason string) string {
	r.mu.Lock()
	allowed := r.allowed[id]
	r.mu.Unlock()
	if allowed {
		return ""
	}
	a := sessions.Approval{
		Kind: sessions.ApprovalWrite, Agent: agentName(req), Reason: cleanText(reason, maxReason),
		Tool: tool, Detail: writeDetail(args), Session: id, Writes: true,
	}
	if snapshot, err := r.manager.Snapshot(r.ctx); err == nil {
		for idx := range snapshot.Sessions {
			if s := &snapshot.Sessions[idx]; s.ID == id {
				env := sessions.EnvironmentOf(r.settings().Environments, s)
				a.Type, a.Target, a.Profile, a.Region = s.ResourceType, s.Target, s.Profile, s.Region
				a.Environment, a.Production = env.Name, env.Production
			}
		}
	}
	grant, err := r.manager.RequestApproval(ctx, a)
	switch {
	case errors.Is(err, sessions.ErrNoView):
		return reasonNoViewWrite
	case errors.Is(err, sessions.ErrApprovalDenied), errors.Is(err, sessions.ErrApprovalExpired):
		return err.Error()
	case err != nil:
		return "the request was withdrawn: " + err.Error()
	}
	// The approving view waits for nothing more: the write runs now.
	releaseGrant(grant)
	if grant.ForSession {
		r.mu.Lock()
		r.allowed[id] = true
		r.mu.Unlock()
	}
	return ""
}

// writeDetail is what a write runs, for the person approving it: its SQL, else its arguments as
// JSON, cut at maxDetail.
func writeDetail(args map[string]any) string {
	detail, ok := args["sql"].(string)
	if !ok || detail == "" {
		raw, err := json.MarshalIndent(args, "", "  ")
		if err != nil {
			return ""
		}
		detail = string(raw)
	}
	if len(detail) > maxDetail {
		detail = detail[:maxDetail] + "…"
	}
	return detail
}

// addReason adds the optional reason property to the input schema of a write tool.
func addReason(schema map[string]any) {
	properties, ok := schema["properties"].(map[string]any)
	if !ok {
		return
	}
	properties["reason"] = map[string]any{
		"type":        "string",
		"description": "why this change is needed, shown to the user when the write must be approved",
	}
}

// takesReason reports whether the relay added the reason property of tool, which the session's
// own tool proto does not have.
func takesReason(tool, proto *mcp.Tool) bool {
	return destructive(proto) && !hasProperty(proto.InputSchema, "reason") && hasProperty(tool.InputSchema, "reason")
}

func hasProperty(schema any, name string) bool {
	raw, err := json.Marshal(schema)
	if err != nil {
		return false
	}
	var m struct {
		Properties map[string]any `json:"properties"`
	}
	if json.Unmarshal(raw, &m) != nil {
		return false
	}
	_, ok := m.Properties[name]
	return ok
}
