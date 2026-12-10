package cli

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/n2jsoft-public-org/airlock/internal/appdir"
	"github.com/n2jsoft-public-org/airlock/internal/config"
	"github.com/n2jsoft-public-org/airlock/internal/connections"
	"github.com/n2jsoft-public-org/airlock/internal/daemon"
	"github.com/n2jsoft-public-org/airlock/internal/environment"
	"github.com/n2jsoft-public-org/airlock/internal/i18n"
	"github.com/n2jsoft-public-org/airlock/internal/jumphost"
	"github.com/n2jsoft-public-org/airlock/internal/ui"
	"github.com/spf13/pflag"
)

// The dashboards built outside this package (the desktop app) resolve the user's settings here, the
// only package reading the config file.

// UseLanguage selects the language of the user's config, else the system's, as Execute does.
func UseLanguage() {
	path, err := appdir.ConfigFile()
	if err != nil {
		path = ""
	}
	i18n.SetLanguage(resolveLanguage(path, os.Getenv, i18n.OSLocale))
}

// EnvironmentSet resolves the environments of the user's config, organization included. An
// unreadable config gives the default.
func EnvironmentSet(ctx context.Context) environment.Set {
	path, err := appdir.ConfigFile()
	if err != nil {
		return environment.Default()
	}
	cfg, err := config.Load(path, organizationFor(ctx, path).Org)
	if err != nil {
		return environment.Default()
	}
	return cfg.EnvironmentSet()
}

// WizardEnv is what a dashboard outside this package needs to open connections as the TUI's wizard
// does: the discovery of the runner following config.json, the stores, and the settings it applies.
type WizardEnv struct {
	Discovery ui.JumphostDiscovery
	// Databases is nil when the saved connections are unavailable: no direct database then.
	Databases    ui.DirectDatabaseStore
	Docker       jumphost.DockerContainers
	Environments environment.Set
	WritesLocked bool
	// MCPDisabled: mcp.enabled is false, no session serves MCP.
	MCPDisabled bool
}

// NewWizardEnv builds the wizard's environment as newDashboardEnv does, without flags: interactive
// runs the AWS sign-ins of its discovery, warnings gets what newDashboardEnv prints.
func NewWizardEnv(ctx context.Context, interactive jumphost.InteractiveFunc, warnings io.Writer) (*WizardEnv, error) {
	configPath, err := appdir.ConfigFile()
	if err != nil {
		return nil, err
	}
	org := organizationFor(ctx, configPath).Org
	cfg, err := config.Load(configPath, org)
	if err != nil {
		return nil, err
	}
	registry, hosts := jumphost.NewSessionRegistry(), newMCPHosts()
	mcpLogDir, err := appdir.LogsDir()
	if err != nil {
		_, _ = fmt.Fprintf(warnings, i18n.T("cli.root.warning_mcp_queries_will"), err) //nolint:errcheck // best-effort warning
	}
	kubeconfigDir, err := appdir.KubeconfigDir()
	if err != nil {
		_, _ = fmt.Fprint(warnings, i18n.Format("cli.root.warning_eks_sessions_will", err)) //nolint:errcheck // best-effort warning
	}
	var prefsPath string
	var databaseStore *connections.Databases
	if saved, openErr := openSavedConnections(warnings); openErr != nil {
		_, _ = fmt.Fprint(warnings, i18n.Format("cli.root.warning_saved_connections_are", openErr)) //nolint:errcheck // best-effort warning
	} else {
		prefsPath, databaseStore = saved.Path(), saved.Databases()
	}
	shared := sharedRunnerOptions(&cfg, org, registry, hosts.For(&cfg), mcpLogDir, kubeconfigDir, databaseStore)
	keychainStore := newKeychain()
	runners := newRunnerSource(configPath, org, func(next config.Config, nextOrg *config.Organization) (*jumphost.Runner, error) {
		options := sharedRunnerOptions(&next, nextOrg, registry, hosts.For(&next), mcpLogDir, kubeconfigDir, databaseStore)
		options.Out, options.Err, options.PrefsPath = io.Discard, io.Discard, prefsPath
		options.Keychain, options.Interactive = keychainStore, interactive
		return jumphost.NewRunner(&options), nil
	})
	if _, err := runners.Current(); err != nil {
		return nil, err
	}
	env := &WizardEnv{
		Discovery: reloadingDiscovery{source: runners}, Docker: shared.Containers,
		Environments: cfg.EnvironmentSet(), WritesLocked: shared.WritesLocked, MCPDisabled: !cfg.MCPEnabled,
	}
	// A nil store must stay a nil interface: the wizard tests for nil.
	if databaseStore != nil {
		env.Databases = databaseStore
	}
	return env, nil
}

// NewSettingsStore returns the store of the Settings screen for the user's config.json, as the
// dashboard builds it, without flags overriding the file.
func NewSettingsStore(ctx context.Context) (ui.SettingsStore, error) {
	path, err := appdir.ConfigFile()
	if err != nil {
		return nil, err
	}
	org := organizationFor(ctx, path)
	store := newConfigSettingsStore(path, org.Org, pflag.NewFlagSet("desktop", pflag.ContinueOnError))
	store.managed = org.Managed
	return store, nil
}

// EnsureDaemon returns a client of the daemon, starting `executable daemon run` detached when none
// answers, as airlock does for itself: executable is the airlock CLI the dashboard found. A daemon
// of another version comes with a *daemon.VersionMismatchError and a usable client.
func EnsureDaemon(ctx context.Context, executable, clientVersion string) (*daemon.Client, error) {
	paths, err := daemon.DefaultPaths()
	if err != nil {
		return nil, err
	}
	return daemon.Ensure(ctx, paths, clientVersion, func() error { return startDaemonFrom(executable) }, daemonLogPath())
}
