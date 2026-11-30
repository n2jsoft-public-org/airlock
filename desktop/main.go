// Command airlock-desktop is a desktop dashboard of the airlock daemon, at the level of the TUI's:
// it lists the sessions with their details, logs and MCP calls, runs their actions, opens new
// connections, and asks before an agent opens one.
package main

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync/atomic"

	"github.com/n2jsoft-public-org/airlock/internal/cli"
	"github.com/n2jsoft-public-org/airlock/internal/daemon"
	"github.com/n2jsoft-public-org/airlock/internal/i18n"
	"github.com/n2jsoft-public-org/airlock/internal/sessions"
	"github.com/n2jsoft-public-org/airlock/internal/version"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

//go:embed frontend
var frontend embed.FS

// releaseVersion is the release tag the app is built from, set by make dist (-ldflags -X): desktop/
// is a Go module of its own, so the binary carries no tag of the root module, which the CLI reads.
var releaseVersion string

// appVersion is the version the app tells the daemon: the release's, else what Go recorded.
func appVersion() string {
	if releaseVersion != "" {
		return releaseVersion
	}
	return version.String()
}

// The icons, the website's logo, are rendered from assets/*.svg by make icons.
var (
	//go:embed assets/icon.png
	appIcon []byte
	//go:embed assets/tray-template.png
	trayTemplateIcon []byte
	//go:embed assets/tray.png
	trayIcon []byte
)

func main() {
	assets, err := fs.Sub(frontend, "frontend")
	if err != nil {
		log.Fatal(err)
	}
	cli.UseLanguage()

	var app *application.App
	emit := func(name string, data any) {
		if app != nil {
			app.Event.Emit(name, data)
		}
	}
	term := &terminal{emit: func(ev termEvent) { emit("airlock:term", ev) }}
	b := &bridge{connect: daemonConnector()}
	wiz := &Wizard{term: term, bridge: b}
	api := &API{bridge: b, term: term, wizard: wiz}

	notifier := notifications.New()
	services := []application.Service{application.NewService(api), application.NewService(wiz)}
	notify := canNotify()
	if notify {
		services = append(services, application.NewService(notifier))
	}
	// shown brings the window up once it exists: a second launch may come before.
	var shown func()
	app = application.New(application.Options{
		Name: "airlock",
		// One app per user: a second launch (Finder, open, the binary) brings this one's window up
		// and quits, rather than adding a second tray icon and window answering the same requests.
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "org.n2jsoft.airlock.desktop",
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				if shown != nil {
					shown()
				}
			},
		},
		Services: services,
		Assets:   application.AssetOptions{Handler: application.BundledAssetFileServer(assets)},
		Icon:     appIcon,
		// A regular app: in the Dock and the app switcher, with the standard menus (Edit: copy, paste).
		// Closing the window keeps it running, as the requests need it.
		Mac: application.MacOptions{
			ActivationPolicy: application.ActivationPolicyRegular,
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		// The id the .desktop file is named after: the window gets its icon and name, on Wayland too.
		Linux: application.LinuxOptions{ApplicationID: "org.n2jsoft.airlock.desktop"},
	})
	api.copy = app.Clipboard.SetText

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:          "airlock",
		Width:          1180,
		Height:         760,
		MinWidth:       860,
		MinHeight:      560,
		Hidden:         true,
		BackgroundType: windowBackground(),
		Mac: application.MacWindow{
			Backdrop:                application.MacBackdropTranslucent,
			TitleBar:                application.MacTitleBarHiddenInset,
			InvisibleTitleBarHeight: 52,
		},
		// Windows 11's counterpart of the translucent backdrop; Windows 10 blurs what is behind.
		Windows: application.WindowsWindow{BackdropType: application.Mica},
	})
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		window.Hide()
		e.Cancel()
	})
	// show brings the window up and gives it the keyboard: for what the user asked for (tray, menu,
	// notification). reveal only brings it up: Focus activates the app, which would take the keys
	// the user is typing in another one; a waiting request is above the other windows all the same.
	show := func() {
		window.Show()
		window.Focus()
	}
	shown = show
	reveal := func() { revealQuietly(window) }

	tray := app.SystemTray.New()
	if runtime.GOOS == "darwin" {
		tray.SetTemplateIcon(trayTemplateIcon)
	} else {
		tray.SetIcon(trayIcon)
	}
	menu := app.Menu.New()
	menu.Add(i18n.T("desktop.tray.open")).OnClick(func(*application.Context) { show() })
	menu.AddSeparator()
	menu.Add(i18n.T("desktop.tray.quit")).OnClick(func(*application.Context) { app.Quit() })
	tray.SetMenu(menu)
	tray.OnClick(show)

	// authorized reports that the user let the app send native notifications.
	var authorized atomic.Bool
	b.changed = func(v view) {
		emit("airlock:view", v)
		tray.SetLabel(trayLabel(v.Cards, len(v.Approvals)))
		window.SetAlwaysOnTop(len(v.Approvals) > 0)
		if len(v.Approvals) == 0 && authorized.Load() {
			// Every notification of the app announces an approval: none is pending any more.
			logErr("notification", notifier.RemoveAllDeliveredNotifications())
		}
	}
	b.lines = func(id sessions.ID, lines []sessions.LogLine, reset bool) {
		emit("airlock:lines", map[string]any{"id": id, "lines": lines, "reset": reset})
	}
	b.rejected = func(ev *sessions.Event) {
		emit("airlock:rejected", rejection(b, ev))
	}
	b.requested = func(a sessions.Approval) {
		reveal()
		n := approvalNotification(&a)
		if authorized.Load() {
			logErr("notification", notifier.SendNotification(n))
			return
		}
		logErr("notification", scriptNotification(n.Title, n.Subtitle+": "+n.Body))
	}
	notifier.OnNotificationResponse(func(notifications.NotificationResult) { show() })
	app.Event.On("airlock:ready", func(*application.CustomEvent) { b.notify() })
	// A click on the Dock icon brings the closed window back.
	app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) { show() })

	ctx, cancel := context.WithCancel(context.Background())
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		if notify {
			granted, askErr := notifier.RequestNotificationAuthorization()
			logErr("notifications", askErr)
			authorized.Store(granted && askErr == nil)
		}
		reveal()
		go func() {
			b.environments = cli.EnvironmentSet(ctx)
			b.run(ctx)
		}()
	})
	err = app.Run()
	cancel()
	if err != nil {
		log.Fatal(err)
	}
}

// daemonConnector returns how the app reaches the daemon: through the airlock command, which
// starts it when it stopped, as airlock does for itself; without the command, it only follows a
// running daemon.
func daemonConnector() func(ctx context.Context) (*daemon.Client, error) {
	executable, cliErr := findCLI()
	return func(ctx context.Context) (*daemon.Client, error) {
		if cliErr == nil {
			return cli.EnsureDaemon(ctx, executable, appVersion())
		}
		paths, err := daemon.DefaultPaths()
		if err != nil {
			return nil, err
		}
		client, err := daemon.Running(ctx, paths, appVersion())
		if client == nil && err == nil {
			err = cliErr
		}
		return client, err
	}
}

// canNotify reports whether notifications can start: macOS sends them only from an .app bundle.
// Without them, the window still pops up for each approval.
func canNotify() bool {
	exe, err := os.Executable()
	return runtime.GOOS != "darwin" || (err == nil && strings.Contains(exe, ".app/Contents/MacOS/"))
}

// scriptNotification shows a notification through AppleScript, where native ones are refused: macOS
// sends them only for an app signed with a certificate. Clicking it opens Script Editor, not the app.
// The texts come from agents: they are passed as arguments, never put in the script.
func scriptNotification(title, body string) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	return exec.Command("osascript", //nolint:gosec // a fixed script; the texts are its arguments.
		"-e", "on run argv",
		"-e", `display notification (item 2 of argv) with title (item 1 of argv) sound name "Glass"`,
		"-e", "end run", title, body).Run()
}

func approvalNotification(a *sessions.Approval) notifications.NotificationOptions {
	title := i18n.T("desktop.notify.waiting")
	if a.Production {
		title = i18n.T("desktop.notify.waiting_prod")
	}
	body := a.Type + " " + a.Target
	switch {
	case a.Kind == sessions.ApprovalWrite:
		title = i18n.T("desktop.notify.write")
		if a.Production {
			title = i18n.T("desktop.notify.write_prod")
		}
		body += " · " + a.Tool
	case a.Writes:
		body += " · " + i18n.T("desktop.notify.writes")
	}
	return notifications.NotificationOptions{
		ID:       fmt.Sprintf("approval-%d", a.ID),
		Title:    title,
		Subtitle: a.Agent,
		Body:     body,
	}
}

// windowBackground lets the desktop show through the window where the system blurs it (macOS,
// Windows); GTK would only make it transparent.
func windowBackground() application.BackgroundType {
	if runtime.GOOS == "linux" {
		return application.BackgroundTypeSolid
	}
	return application.BackgroundTypeTranslucent
}
