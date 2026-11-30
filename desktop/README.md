# airlock desktop (prototype)

A desktop dashboard of the airlock daemon, built with [Wails v3](https://v3.wails.io), at the level of
the TUI's dashboard. It joins the daemon as one more dashboard, like a terminal running `airlock`, and
speaks the TUI's words (its i18n keys, English or French):

- the sessions on the left, the selected one's details on the right (addresses, AWS, uptime, auth,
  sign-in, IDE, MCP, KUBECONFIG, error), its live logs and MCP calls below;
- the TUI's actions: copy, show password, choose credentials, sign in to AWS, restart, stop, remove,
  stop every session and the daemon, with the TUI's keys (`n r x c p a Q ,`, arrows, `1-9`, `tab`,
  `g`, `?`);
- the Settings screen of config.json: its sections, each setting's value, source and editor, checked
  as it is typed, saved or reset to its default;
- a database rejecting a direct or Docker password opens its review again, as in the TUI;
- the new-connection wizard: saved connections, type, profile, region, targets or a search of every
  type, review (port, sign-in method, user, password, secret, MCP writes), direct databases (list,
  add, edit, delete, review) and Docker containers, run with the TUI's rules (`internal/ui`);
- AWS sign-ins (`airlock sso-login`) in a window terminal, where an MFA code can be typed;
- agent requests the settings prompt for (production, writes) pop the window up: Deny is a key (N,
  Esc), Allow only a click; keys and clicks wait one second, as the window pops up under the user's
  hands;
- a regular app, in the Dock and the app switcher; closing its window keeps it running; one per
  user: launching it again brings its window up;
- the menu-bar label counts the open sessions, `⏳ n` while requests wait, `PROD n/m` while
  production ones are open.

It is its own Go module so that Wails, and the cgo it needs on macOS and Linux, stay out of the CLI.
`internal/cli/desktop.go` and `internal/ui/desktop.go` export what it reuses.

## Run

```sh
make run   # builds bin/Airlock.app and opens it (macOS)
make build # the bare binary: no notifications on macOS, the window still pops up
make test
make icons # renders assets/*.svg (the website's logo) into the app, tray and bundle icons (macOS)
make dist VERSION=v1.2.3 # the universal Airlock.app of a release, zipped into dist/ (macOS)
```

macOS sends native notifications only from an `.app` bundle signed with a certificate:
`make app` signs with the first Apple Development or Developer ID certificate of the keychain
(`SIGN=` picks another). Signed ad hoc, the app falls back to AppleScript notifications, which open
Script Editor when clicked.

While it is open, the app keeps a daemon running: when none answers, it starts one with the
airlock command (found on the PATH, in `AIRLOCK_INSTALL_DIR`, `~/.local/bin`, `~/go/bin`, Homebrew's
or `/usr/local/bin`), as airlock does in daemon mode. Stopping every session and the daemon from the
app thus gives a fresh daemon.

## Known limits

- The settings screen edits the AI clients and the environments as text, in the syntax their
  description gives; the TUI has dedicated editors for them.
- Openings register their IDE data source and MCP client files in the project folder chosen in the
  review (remembered); left empty, in the runner's working directory, where the TUI uses its own.
- The environments setting is read at start.
- A daemon of another release is followed as long as its protocol matches.
- Released for macOS, Windows and Linux. The release workflow builds the macOS app on a macOS
  runner (its `desktop` job), GoReleaser attaches it, and `homebrew/publish-cask.sh` writes the
  `airlock-desktop` cask to the tap. Wails needs no cgo on Windows: GoReleaser builds that app
  itself and publishes its Scoop manifest and winget package beside airlock's. On Linux, Wails'
  experimental purego backend (`-tags purego`) loads GTK 4 and WebKitGTK 6.0 at run time:
  GoReleaser cross-builds it too, into `.deb` and `.rpm` packages with a `.desktop` file
  (`linux/`) named after the app id, `org.n2jsoft.airlock.desktop`.
- Windows has not been tried by hand yet: the window's Mica backdrop, notifications and the
  sign-in terminal are written for it but only cross-compiled.
