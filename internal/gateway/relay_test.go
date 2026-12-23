package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/n2jsoft-public-org/airlock/internal/dbmcp"
	"github.com/n2jsoft-public-org/airlock/internal/dynamomcp"
	"github.com/n2jsoft-public-org/airlock/internal/jumphost"
	"github.com/n2jsoft-public-org/airlock/internal/mcpserve"
	"github.com/n2jsoft-public-org/airlock/internal/s3mcp"
	"github.com/n2jsoft-public-org/airlock/internal/sessions"
	"github.com/n2jsoft-public-org/airlock/internal/sessions/sessionstest"
	"github.com/n2jsoft-public-org/airlock/internal/sqsmcp"
)

// relayServer is a gateway server with the relayed tools only, applying settings, and a client of it.
func relayServer(t *testing.T, m *sessions.Manager, settings *Settings) (*relay, *mcp.ClientSession) {
	t.Helper()
	r := newRelay(t.Context(), m, time.Now, func() Settings { return *settings })
	t.Cleanup(r.closeAll)
	server := mcp.NewServer(&mcp.Implementation{Name: "airlock", Version: serverVersion}, nil)
	if err := r.add(t.Context(), server); err != nil {
		t.Fatal(err)
	}
	return r, connect(t, server)
}

func TestRelayedToolsMirrorTheSessionTools(t *testing.T) {
	m, _ := newTestManager(t, sessionstest.NewRunner())
	_, cs := relayServer(t, m, &Settings{})
	res, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	tools := map[string]*mcp.Tool{}
	for _, tool := range res.Tools {
		tools[tool.Name] = tool
	}
	for _, name := range []string{"db_list_databases", "db_list_tables", "db_describe_table", "db_query", "db_export", "db_query_plan", "db_run_script", "db_execute",
		"k8s_list_namespaces", "k8s_list_resource_types", "k8s_list_resources", "k8s_get_resource", "k8s_pod_logs", "k8s_list_events",
		"cache_info", "cache_scan_keys", "cache_get_key", "cache_command", "cache_execute"} {
		tool, ok := tools[name]
		if !ok {
			t.Errorf("missing %s", name)
			continue
		}
		schema, _ := tool.InputSchema.(map[string]any) //nolint:errcheck // checked through required.
		required, _ := schema["required"].([]any)      //nolint:errcheck // checked below.
		if !slices.Contains(required, any("session")) {
			t.Errorf("%s: session is not required: %v", name, schema)
		}
	}
	if strings.Contains(tools["db_query"].Description, "PostgreSQL") {
		t.Fatalf("db_query names one dialect: %q", tools["db_query"].Description)
	}
	if desc := tools["db_query_plan"].Description; !strings.Contains(desc, "SQL Server") || !strings.Contains(desc, "PostgreSQL") {
		t.Fatalf("db_query_plan must serve both engines: %q", desc)
	}
	if desc := tools["db_run_script"].Description; !strings.Contains(desc, "SQL Server") || !strings.Contains(desc, "PostgreSQL") || !tools["db_run_script"].Annotations.ReadOnlyHint {
		t.Fatalf("db_run_script must serve every engine, read-only: %q", desc)
	}
	if hint := tools["db_execute"].Annotations.DestructiveHint; hint == nil || !*hint {
		t.Fatal("db_execute must keep its destructive hint")
	}
}

func TestRelayCallsTheSessionServer(t *testing.T) {
	runner := sessionstest.NewRunner()
	m, _ := newTestManager(t, runner)
	q := &fakeQuerier{}
	id := openDirect(t, m, runner, "billing", dbmcp.NewServer(&dbmcp.ServerConfig{Name: "airlock-billing", Target: "billing"}, q), false, "")
	r, cs := relayServer(t, m, &Settings{AgentWrites: true})

	text, isError := callTool(t, cs, "db_query", map[string]any{"session": int(id), "sql": "select 1"})
	if isError || !strings.Contains(text, `"row_count":1`) {
		t.Fatalf("db_query = %q (error %v)", text, isError)
	}
	// Review Focus 4: a quoted id works too.
	if text, isError = callTool(t, cs, "db_query", map[string]any{"session": itoa(id), "sql": "select 2"}); isError {
		t.Fatalf("quoted session id refused: %q", text)
	}
	if got := q.ran(); !slices.Equal(got, []string{"select 1", "select 2"}) {
		t.Fatalf("queries = %v", got)
	}
	if _, ok := r.lastCallOf(id); !ok {
		t.Fatal("the call time of the session must be recorded")
	}
	if text, isError = callTool(t, cs, "db_execute", map[string]any{"session": int(id), "sql": "delete from t"}); !isError || !strings.Contains(text, "read-only") {
		t.Fatalf("execute on a read-only session = %q", text)
	}
}

func TestRelayRefusals(t *testing.T) {
	runner := sessionstest.NewRunner()
	m, _ := newTestManager(t, runner)
	runner.AWS("platform", "eks")
	runner.WithMCP("platform", &sessionstest.MCPServer{S: mcp.NewServer(&mcp.Implementation{Name: "k", Version: "1"}, nil)})
	eks, err := m.Open(t.Context(), sessions.OpenRequest{Options: jumphost.Options{ResourceType: "eks", Name: "platform"}})
	if err != nil {
		t.Fatal(err)
	}
	plain := openDirect(t, m, runner, "plain", nil, false, "")
	_, cs := relayServer(t, m, &Settings{})

	cases := []struct {
		args map[string]any
		tool string
		want string
	}{
		{tool: "db_query", args: map[string]any{"sql": "select 1"}, want: "session is required"},
		{tool: "db_query", args: map[string]any{"session": 99, "sql": "select 1"}, want: "no session 99; call list_sessions"},
		{tool: "db_query", args: map[string]any{"session": int(eks), "sql": "select 1"}, want: "k8s_"},
		{tool: "db_list_databases", args: map[string]any{"session": int(plain)}, want: "has no MCP server"},
	}
	for _, tc := range cases {
		if text, isError := callTool(t, cs, tc.tool, tc.args); !isError || !strings.Contains(text, tc.want) {
			t.Errorf("%s %v = %q (error %v), want %q", tc.tool, tc.args, text, isError, tc.want)
		}
	}
	if err := m.Stop(t.Context(), plain); err != nil {
		t.Fatal(err)
	}
	if text, isError := callTool(t, cs, "db_list_databases", map[string]any{"session": int(plain)}); !isError || !strings.Contains(text, "ended") {
		t.Fatalf("ended session = %q", text)
	}
}

// F2: with agentWrites false, no session takes writes through the gateway, the user's included.
func TestRelayExecuteFollowsAgentWrites(t *testing.T) {
	runner := sessionstest.NewRunner()
	m, _ := newTestManager(t, runner)
	q := &fakeQuerier{}
	id := openDirect(t, m, runner, "billing", dbmcp.NewServer(&dbmcp.ServerConfig{Name: "airlock-billing", Target: "billing", AllowWrites: true}, q), true, "")
	args := map[string]any{"session": int(id), "sql": "delete from t"}

	r, off := relayServer(t, m, &Settings{})
	var audited []mcpserve.ToolEvent
	r.audit("airlock", func(e *mcpserve.ToolEvent) { audited = append(audited, *e) })
	if text, isError := callTool(t, off, "db_execute", args); !isError || !strings.Contains(text, "agent writes are off") {
		t.Fatalf("execute with agentWrites false = %q (error %v)", text, isError)
	}
	if got := q.executed(); len(got) != 0 {
		t.Fatalf("executed = %v", got)
	}
	// The refused attempt is in the audit log, with what the agent tried.
	if len(audited) != 1 || audited[0].Tool != "db_execute" || audited[0].Server != "airlock" || audited[0].Target != "billing" ||
		audited[0].SQL != "delete from t" || !strings.HasPrefix(audited[0].Decision, "refused: agent writes are off") {
		t.Fatalf("audited = %+v", audited)
	}
	_, on := relayServer(t, m, &Settings{AgentWrites: true})
	if text, isError := callTool(t, on, "db_execute", args); isError {
		t.Fatalf("execute with agentWrites true = %q", text)
	}
	if got := q.executed(); !slices.Equal(got, []string{"delete from t"}) {
		t.Fatalf("executed = %v", got)
	}
}

func itoa(id sessions.ID) string { return strconv.Itoa(int(id)) }

func TestAgentName(t *testing.T) {
	cases := map[string]string{"claude-code/2.1.0 (darwin)": "claude-code", "": "agent", "<script>": "script", "Codex CLI": "Codex", "Go-http-client/1.1": "agent", "claude-ai/0.1.0": "claude-ai"}
	for ua, want := range cases {
		req := &mcp.CallToolRequest{Extra: &mcp.RequestExtra{Header: http.Header{"User-Agent": {ua}}}}
		if got := agentName(req); got != want {
			t.Errorf("agentName(%q) = %q, want %q", ua, got, want)
		}
	}
	if agentName(&mcp.CallToolRequest{}) != "agent" {
		t.Fatal("no header gives agent")
	}
}

func TestDynamoDBSessionsServeTheDynamoTools(t *testing.T) {
	if kindOf("dynamodb") != kindDynamo {
		t.Fatalf("kindOf(dynamodb) = %q", kindOf("dynamodb"))
	}
	if !slices.Contains(openableTypes, "dynamodb") {
		t.Fatal("dynamodb must be openable")
	}
	cs, err := connectClient(t.Context(), prototype(kindDynamo))
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close() //nolint:errcheck // an in-memory session.
	listed, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, proto := range listed.Tools {
		tool, rerr := relayTool(kindDynamo, proto)
		if rerr != nil {
			t.Fatal(rerr)
		}
		names = append(names, tool.Name)
	}
	if !slices.Contains(names, "dynamo_query") || !slices.Contains(names, "dynamo_put_item") {
		t.Fatalf("tools = %v", names)
	}
}

// Every destructive relayed tool follows agentWrites and the session's writes, not only execute.
func TestRelayDestructiveDynamoToolsFollowWrites(t *testing.T) {
	runner := sessionstest.NewRunner()
	m, _ := newTestManager(t, runner)
	for _, writes := range []bool{true, false} {
		region := "eu-west-1"
		if !writes {
			region = "eu-west-3"
		}
		runner.DynamoDB(region)
		server := dynamomcp.NewServer(&dynamomcp.ServerConfig{Name: "dynamodb-" + region, Region: region, AllowWrites: writes}, nil, nil)
		runner.WithMCP(region, &sessionstest.MCPServer{S: server, Writes: writes})
		id, err := m.Open(t.Context(), sessions.OpenRequest{Options: jumphost.Options{ResourceType: sessions.DynamoDBResourceType, Name: region}})
		if err != nil {
			t.Fatal(err)
		}
		args := map[string]any{"session": int(id), "table": "t", "item": map[string]any{"pk": "1"}}
		_, off := relayServer(t, m, &Settings{})
		for _, tool := range []string{"dynamo_put_item", "dynamo_update_item", "dynamo_delete_item"} {
			if text, isError := callTool(t, off, tool, args); !isError || !strings.Contains(text, "agent writes are off") {
				t.Fatalf("%s with agentWrites false = %q (error %v)", tool, text, isError)
			}
		}
		if !writes {
			_, on := relayServer(t, m, &Settings{AgentWrites: true})
			if text, isError := callTool(t, on, "dynamo_put_item", args); !isError || !strings.Contains(text, "read-only") {
				t.Fatalf("put_item on a read-only session = %q (error %v)", text, isError)
			}
		}
	}
}

// A tool is a read only when it says so: one that forgets its annotations needs the user's agreement.
func TestModifiesUnlessDeclaredReadOnly(t *testing.T) {
	for name, tc := range map[string]struct {
		annotations *mcp.ToolAnnotations
		want        bool
	}{
		"no annotations":            {nil, true},
		"empty annotations":         {&mcp.ToolAnnotations{}, true},
		"not destructive":           {&mcp.ToolAnnotations{DestructiveHint: new(false)}, true},
		"destructive":               {&mcp.ToolAnnotations{DestructiveHint: new(true)}, true},
		"read-only":                 {&mcp.ToolAnnotations{ReadOnlyHint: true}, false},
		"read-only and destructive": {&mcp.ToolAnnotations{ReadOnlyHint: true, DestructiveHint: new(true)}, true},
	} {
		if got := modifies(&mcp.Tool{Name: "t", Annotations: tc.annotations}); got != tc.want {
			t.Errorf("%s: modifies = %v, want %v", name, got, tc.want)
		}
	}
}

// Every session tool declares whether it reads or writes: a forgotten annotation fails here rather
// than asking the user to approve a read.
func TestSessionToolsDeclareReadOrWrite(t *testing.T) {
	for _, k := range kinds {
		cs, err := connectClient(t.Context(), prototype(k))
		if err != nil {
			t.Fatal(err)
		}
		listed, err := cs.ListTools(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, tool := range listed.Tools {
			if a := tool.Annotations; a == nil || a.ReadOnlyHint == (a.DestructiveHint != nil && *a.DestructiveHint) {
				t.Errorf("%s_%s must set either ReadOnlyHint or DestructiveHint", k, tool.Name)
			}
		}
		if err := cs.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// A relayed result keeps its text only: the client decoding of its structured content would round
// big integers through float64.
func TestRelayedDynamoItemKeepsBigIntegersExact(t *testing.T) {
	const item = `{"found":true,"item":{"pk":12345678901234567890}}`
	server := mcp.NewServer(&mcp.Implementation{Name: "dynamodb", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "get_item"}, func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: item}}, StructuredContent: json.RawMessage(item)}, nil, nil
	})
	runner := sessionstest.NewRunner()
	m, _ := newTestManager(t, runner)
	runner.DynamoDB("eu-west-3")
	runner.WithMCP("eu-west-3", &sessionstest.MCPServer{S: server})
	id, err := m.Open(t.Context(), sessions.OpenRequest{Options: jumphost.Options{ResourceType: sessions.DynamoDBResourceType, Name: "eu-west-3"}})
	if err != nil {
		t.Fatal(err)
	}
	_, cs := relayServer(t, m, &Settings{})
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "dynamo_get_item", Arguments: map[string]any{"session": int(id), "table": "t", "key": map[string]any{"pk": 1}}})
	if err != nil {
		t.Fatal(err)
	}
	if text, ok := res.Content[0].(*mcp.TextContent); !ok || res.IsError || res.StructuredContent != nil || text.Text != item {
		t.Fatalf("res = %+v, %v", res, err)
	}
}

func TestS3SessionsServeTheS3Tools(t *testing.T) {
	if kindOf("s3") != kindS3 {
		t.Fatalf("kindOf(s3) = %q", kindOf("s3"))
	}
	if !slices.Contains(openableTypes, "s3") {
		t.Fatal("s3 must be openable")
	}
	cs, err := connectClient(t.Context(), prototype(kindS3))
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close() //nolint:errcheck // an in-memory session.
	listed, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, proto := range listed.Tools {
		tool, rerr := relayTool(kindS3, proto)
		if rerr != nil {
			t.Fatal(rerr)
		}
		names = append(names, tool.Name)
	}
	if !slices.Contains(names, "s3_get_object") || !slices.Contains(names, "s3_put_object") {
		t.Fatalf("tools = %v", names)
	}
}

// An image read through the gateway reaches the agent as an image, not only as text.
func TestRelayedS3ImageReachesTheAgent(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "s3", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "get_object"}, func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{
			&mcp.TextContent{Text: `{"key":"a.png","size":4}`}, &mcp.ImageContent{Data: []byte("\x89PNG"), MIMEType: "image/png"},
		}}, nil, nil
	})
	runner := sessionstest.NewRunner()
	m, _ := newTestManager(t, runner)
	runner.S3()
	runner.WithMCP(s3mcp.Target, &sessionstest.MCPServer{S: server})
	id, err := m.Open(t.Context(), sessions.OpenRequest{Options: jumphost.Options{ResourceType: sessions.S3ResourceType, Name: s3mcp.Target}})
	if err != nil {
		t.Fatal(err)
	}
	_, cs := relayServer(t, m, &Settings{})
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "s3_get_object", Arguments: map[string]any{"session": int(id), "bucket": "b", "key": "a.png"}})
	if err != nil || res.IsError || len(res.Content) != 2 {
		t.Fatalf("res = %+v, %v", res, err)
	}
	if image, ok := res.Content[1].(*mcp.ImageContent); !ok || image.MIMEType != "image/png" || string(image.Data) != "\x89PNG" {
		t.Fatalf("content = %#v", res.Content[1])
	}
}

func TestLogsSessionsServeTheLogsTools(t *testing.T) {
	if kindOf("logs") != kindLogs || !slices.Contains(openableTypes, "logs") {
		t.Fatalf("kindOf(logs) = %q, openable = %v", kindOf("logs"), openableTypes)
	}
	cs, err := connectClient(t.Context(), prototype(kindLogs))
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close() //nolint:errcheck // an in-memory session.
	listed, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, proto := range listed.Tools {
		tool, rerr := relayTool(kindLogs, proto)
		if rerr != nil {
			t.Fatal(rerr)
		}
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	if want := []string{"logs_filter_events", "logs_list_log_groups", "logs_list_log_streams", "logs_query"}; !slices.Equal(names, want) {
		t.Fatalf("tools = %v, want %v", names, want)
	}
}

func TestSQSSessionsServeTheSQSToolsAndRefuseTheDestructiveOnesWithoutWrites(t *testing.T) {
	if kindOf("sqs") != kindSQS || !slices.Contains(openableTypes, "sqs") {
		t.Fatalf("kindOf(sqs) = %q, openable = %v", kindOf("sqs"), openableTypes)
	}
	cs, err := connectClient(t.Context(), prototype(kindSQS))
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close() //nolint:errcheck // an in-memory session.
	listed, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, proto := range listed.Tools {
		tool, rerr := relayTool(kindSQS, proto)
		if rerr != nil {
			t.Fatal(rerr)
		}
		names = append(names, tool.Name)
	}
	for _, want := range []string{"sqs_list_queues", "sqs_peek_messages", "sqs_repost_message", "sqs_delete_message"} {
		if !slices.Contains(names, want) {
			t.Fatalf("tools = %v, missing %s", names, want)
		}
	}

	runner := sessionstest.NewRunner()
	m, _ := newTestManager(t, runner)
	runner.SQS("eu-west-3")
	server := sqsmcp.NewServer(&sqsmcp.ServerConfig{Name: "sqs-eu-west-3", Region: "eu-west-3"}, nil, nil, nil)
	runner.WithMCP("eu-west-3", &sessionstest.MCPServer{S: server})
	id, err := m.Open(t.Context(), sessions.OpenRequest{Options: jumphost.Options{ResourceType: sessions.SQSResourceType, Name: "eu-west-3"}})
	if err != nil {
		t.Fatal(err)
	}
	_, on := relayServer(t, m, &Settings{AgentWrites: true})
	if text, isError := callTool(t, on, "sqs_peek_messages", map[string]any{"session": int(id), "queue": "q"}); !isError || !strings.Contains(text, "read-only") {
		t.Fatalf("peek_messages on a read-only session = %q (error %v)", text, isError)
	}
}
