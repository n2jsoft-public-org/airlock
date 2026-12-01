package gateway

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/n2jsoft-public-org/airlock/internal/sessions/sessionstest"
)

// signInToolset serves the gateway tools with a shared AWS config holding dev and mfa, a role
// asking for an MFA code.
func signInToolset(t *testing.T, d *fakeDiscovery) *mcp.ClientSession {
	t.Helper()
	dir := t.TempDir()
	config := filepath.Join(dir, "config")
	content := "[profile dev]\nregion = eu-west-3\n\n" +
		"[profile mfa]\nrole_arn = arn:aws:iam::1:role/r\nmfa_serial = arn:aws:iam::1:mfa/u\nsource_profile = dev\n"
	if err := os.WriteFile(config, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	// The SDK loads a role's source_profile only when it has credentials.
	credentials := filepath.Join(dir, "credentials")
	if err := os.WriteFile(credentials, []byte("[dev]\naws_access_key_id = AKIDTEST\naws_secret_access_key = secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_CONFIG_FILE", config)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", credentials)
	m, _ := newTestManager(t, sessionstest.NewRunner())
	cs, _ := newToolset(t, m, &Settings{}, d, nil)
	return cs
}

func TestSignIn(t *testing.T) {
	d := &fakeDiscovery{}
	cs := signInToolset(t, d)
	text, isError := callTool(t, cs, "sign_in", map[string]any{"profile": "dev"})
	if isError || !strings.Contains(text, "signed in to profile dev") {
		t.Fatalf("sign_in = %q", text)
	}
	if !slices.Equal(d.signIns, []string{"dev"}) {
		t.Fatalf("signIns = %v", d.signIns)
	}
}

// A profile without a region signs in in the region airlock resolves for it (the configured default),
// as its sessions do: STS needs one.
func TestSignInResolvesTheRegion(t *testing.T) {
	d := &fakeDiscovery{}
	cs := signInToolset(t, d)
	if text, isError := callTool(t, cs, "sign_in", map[string]any{"profile": "dev"}); isError {
		t.Fatalf("sign_in = %q", text)
	}
	if !slices.Equal(d.signInRegions, []string{"eu-west-3"}) {
		t.Fatalf("signed in with regions %v", d.signInRegions)
	}
}

// Review Focus 4: an empty or unknown profile never reaches AWS.
func TestSignInUnknownProfile(t *testing.T) {
	d := &fakeDiscovery{}
	cs := signInToolset(t, d)
	for _, profile := range []string{"nope", ""} {
		if text, isError := callTool(t, cs, "sign_in", map[string]any{"profile": profile}); !isError || !strings.Contains(text, "unknown AWS profile") {
			t.Fatalf("sign_in %q = %q", profile, text)
		}
	}
	if len(d.signIns) != 0 {
		t.Fatalf("signIns = %v", d.signIns)
	}
}

func TestSignInMFAProfile(t *testing.T) {
	d := &fakeDiscovery{}
	cs := signInToolset(t, d)
	if text, isError := callTool(t, cs, "sign_in", map[string]any{"profile": "mfa"}); !isError || !strings.Contains(text, "airlock sso-login --profile mfa") {
		t.Fatalf("sign_in = %q", text)
	}
	if len(d.signIns) != 0 {
		t.Fatalf("signIns = %v", d.signIns)
	}
}

func TestSignInFailure(t *testing.T) {
	cs := signInToolset(t, &fakeDiscovery{signInErr: errors.New("boom")})
	if text, isError := callTool(t, cs, "sign_in", map[string]any{"profile": "dev"}); !isError || !strings.Contains(text, "sign-in of profile dev failed: boom") {
		t.Fatalf("sign_in = %q", text)
	}
}

// Review Focus 3: a client giving up stops the wait for the confirmation.
func TestSignInContextCanceled(t *testing.T) {
	d := &fakeDiscovery{signInBlock: true, signInStopped: make(chan struct{})}
	cs := signInToolset(t, d)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	go func() {
		_, _ = cs.CallTool(ctx, &mcp.CallToolParams{Name: "sign_in", Arguments: map[string]any{"profile": "dev"}}) //nolint:errcheck // canceled on purpose.
	}()
	select {
	case <-d.signInStopped:
	case <-time.After(2 * time.Second):
		t.Fatal("the sign-in kept waiting after the client gave up")
	}
}
