package gateway

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/n2jsoft-public-org/airlock/internal/awsapi"
	"github.com/n2jsoft-public-org/airlock/internal/mcpserve"
)

// signInTimeout bounds the wait for the user's confirmation, under the device code's 10-minute expiry.
const signInTimeout = 5 * time.Minute

type signInInput struct {
	Profile string `json:"profile" jsonschema:"AWS profile whose sign-in expired, as the failed call named it"`
}

// signIn signs a profile in from the daemon: the runner opens the device-code page in the browser
// itself, the context carrying no terminal to run airlock sso-login on.
func (t *toolset) signIn(ctx context.Context, _ *mcp.CallToolRequest, in signInInput) (*mcp.CallToolResult, any, error) {
	profile := strings.TrimSpace(in.Profile)
	audit := &mcpserve.ToolEvent{Time: t.now(), Server: t.name, Tool: "sign_in", Profile: profile}
	refuse := func(format string, args ...any) (*mcp.CallToolResult, any, error) {
		text := fmt.Sprintf(format, args...)
		audit.Decision = "refused: " + text
		t.record(audit)
		return refusal("%s", text), nil, nil
	}

	// The profile comes from the agent: only one of the shared config reaches AWS.
	if profiles, err := awsapi.Profiles(); err != nil || profile == "" || !slices.Contains(profiles, profile) {
		return refuse("unknown AWS profile %q: pick one of list_targets' profiles", profile)
	}
	if awsapi.MFAProfile(ctx, profile) {
		return refuse("profile %s asks for an MFA code: ask the user to run airlock sso-login --profile %s", profile, profile)
	}
	discovery, err := t.discovery()
	if err != nil {
		return refuse("airlock cannot sign in: %v", err)
	}
	signCtx, cancel := context.WithTimeout(ctx, signInTimeout)
	defer cancel()
	// STS needs a region: a profile without one uses the configured default, as its sessions do.
	if err := discovery.SignIn(signCtx, profile, discovery.ResolveRegion(ctx, profile)); err != nil {
		return refuse("sign-in of profile %s failed: %v", profile, err)
	}
	t.manager.MarkSignedIn(profile)
	audit.Decision = "signed in"
	t.record(audit)
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "signed in to profile " + profile + ": retry the call that failed"}}}, nil, nil
}
