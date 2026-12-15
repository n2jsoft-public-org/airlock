# Privacy policy

Effective date: 15 December 2026. This policy covers airlock, the `airlock` command-line tool, and
airlock desktop, its desktop app, published by N2JSoft at
<https://github.com/n2jsoft-public-org/airlock> and through Homebrew, Scoop, winget and Linux
packages.

## In short

airlock runs on your computer. N2JSoft runs no server for it: airlock sends nothing to N2JSoft,
has no telemetry, no analytics and no crash reporting, and N2JSoft never receives your
credentials, your data or your logs. What airlock reads and writes stays on your computer, except
what it sends, on your behalf, to the services you connect it to (listed below).

## What airlock accesses

To open the connections you ask for, airlock uses:

- **AWS credentials and profiles**: your AWS CLI configuration and the sessions of the profiles you
  pick (AWS SSO, MFA or `aws login`). airlock asks AWS for short-lived tokens with them: RDS IAM
  authentication tokens, EKS tokens, ElastiCache IAM tokens.
- **Database and cache credentials**: user names and passwords you type, the secrets you choose in
  AWS Secrets Manager, and the passwords of local Docker containers.
- **The resources themselves**: databases, Kubernetes clusters, caches, DynamoDB tables, S3
  buckets, CloudWatch Logs, SQS queues and SNS topics you open, and what you or your AI assistants
  read from them or write to them.
- **A GitHub token**, when one is available (`GH_TOKEN`, `GITHUB_TOKEN`, or the GitHub CLI's), to
  check and install updates and to read an organization configuration hosted on GitHub.

## What airlock stores on your computer

Everything below lives in airlock's configuration directory (`~/.config/airlock`,
`%APPDATA%\airlock` on Windows, `$XDG_CONFIG_HOME/airlock` when set) unless stated otherwise. Files
that may hold sensitive values are readable by your user only.

| Data | Where | Kept |
|---|---|---|
| Settings | `config.json` | until you change or delete it |
| Saved connections (names, hosts, ports, user names, AWS profiles; no passwords) | `saved-connections.json` | until you remove them |
| Database passwords you choose to save, the GitHub token of an organization configuration | the OS keychain (macOS Keychain, Windows Credential Manager, Secret Service on Linux), under the service `airlock` | until you remove them |
| **MCP audit log**: every tool call made through airlock's MCP servers, with its time, tool, target, SQL, Kubernetes request or cache command, duration, errors and approval decisions. Result rows are never logged. | `logs/mcp-queries-YYYY-MM-DD.jsonl`, one file per day | until you delete them: airlock never deletes them |
| Daemon log (connections opened and closed, errors) | `logs/daemon.log`, plus the previous one as `daemon.log.1` | replaced as it grows |
| Query exports an assistant asks for | `exports/` | until you delete them |
| Kubeconfig files of open EKS sessions | `kube/` | while the session is open |
| Result of the last update check | the configuration directory | replaced at each check |
| The last 500 MCP calls of each session, shown in the dashboard | memory only | until the session or the daemon ends |

When you ask for it, airlock also writes outside this directory: the MCP server entries of your AI
clients (`.mcp.json`, `.vscode/mcp.json`, `~/.cursor/mcp.json` and similar), the agent skill files,
and the data sources of an IntelliJ project (`.idea/dataSources.xml`). These hold connection
details, never passwords.

## What airlock sends, and to whom

airlock only contacts:

- **AWS**, with your credentials, to sign in, list your resources, start Session Manager port
  forwarding through your jumphost, read the secrets you choose, and serve the AWS tools you or
  your assistants call. AWS processes this under your agreement with AWS.
- **Your databases, clusters and caches**, with the credentials you provide, to run what you or
  your assistants ask.
- **Your AI clients**, running on your computer (Claude Code, VS Code, Cursor, Codex, Gemini CLI and
  others), through the MCP servers airlock serves on `localhost`. A tool's answer (query results,
  log lines, object contents…) goes to the assistant that called it. What that client then sends to
  its AI provider is governed by that client's and provider's privacy policies, not this one.
  Assistants only reach the resources opened in airlock, and the airlock dashboard can ask for your
  approval before an assistant opens one. `mcp.enabled: false` in `config.json` (or `--no-mcp`) turns MCP
  off.
- **GitHub** (`api.github.com`), to check for a new release (about once a day, in the
  background), to download one when you run `airlock update`, and to read an organization
  configuration you point airlock to. After installing a release, the installer and
  `airlock update` add a 🚀 reaction to that release with your GitHub account, so its reactions show
  which accounts installed it. This is public on GitHub.
- **An organization configuration URL** you or your administrator set, to download it.

airlock does not sell, rent or share your data with anyone, and uses it for no purpose other than
the connections and tools you ask for.

## Your controls

- `AIRLOCK_NO_UPDATE_CHECK=1` turns off the background update check.
- `AIRLOCK_NO_TRACKING=1` turns off the install reaction; without a GitHub token there is none.
- `mcp.enabled: false` in `config.json`, or the **MCP** toggle of the Settings screen, turns off
  every MCP server.
- Delete the audit logs, exports or any file above at any time; airlock recreates what it needs.
- `airlock uninstall --purge` removes airlock with your settings, history, logs and saved
  passwords (for an installer install; with a package manager, uninstall the package and delete the
  configuration directory and the keychain entries named `airlock`).

## Children

airlock is a developer tool, not directed at children, and collects no data about them.

## Changes

Changes to this policy are published on this page and in the repository's history:
<https://github.com/n2jsoft-public-org/airlock/commits/main/docs/privacy.md>.

## Contact

Questions about this policy: open an issue at
<https://github.com/n2jsoft-public-org/airlock/issues>.
