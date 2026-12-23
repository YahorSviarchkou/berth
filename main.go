package main

import (
	"embed"
	"fmt"
	"io"
	"log"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/YahorSviarchkou/berth/internal/desktop"
	"github.com/YahorSviarchkou/berth/internal/docker"
	"github.com/YahorSviarchkou/berth/internal/events"
	"github.com/YahorSviarchkou/berth/internal/notices"
	"github.com/YahorSviarchkou/berth/internal/scenarios"
	"github.com/YahorSviarchkou/berth/internal/stats"
	"github.com/YahorSviarchkou/berth/internal/update"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/trayicon.png
var trayIcon []byte

// version is the Berth release version. Release builds set it at build
// time with -ldflags "-X main.version=X.Y.Z"; every other build says dev.
var version = "dev"

// The binding generator reads these calls to type the events for the
// frontend, so they stay in init with constant names.
func init() {
	application.RegisterEvent[events.Change]("docker:changed")
	application.RegisterEvent[DockerState]("docker:state")
	application.RegisterEvent[[]stats.Sample]("stats:list")
	application.RegisterEvent[stats.Sample]("stats:container")
	application.RegisterEvent[LogBatch]("logs:lines")
	application.RegisterEvent[StreamError]("stream:error")
	application.RegisterEvent[StreamEnded]("stream:ended")
	application.RegisterEvent[scenarios.Output]("scenario:output")
	application.RegisterEvent[scenarios.Done]("scenario:done")
	// Paths of files dropped onto the window, for Open….
	application.RegisterEvent[[]string]("files:dropped")
	// true when the window is shown again, false when it hides to the tray
	// or minimises.
	application.RegisterEvent[bool]("app:visibility")
	application.RegisterEvent[notices.Update]("notices:changed")
	// A click on a desktop notification: open what the entry is about.
	application.RegisterEvent[string]("notices:open")
	application.RegisterEvent[update.Notice]("update:available")
	// The tray's Check for updates…: open the version popover and check.
	application.RegisterEvent[application.Void]("update:check")
}

func main() {
	if printVersion(os.Args[1:], os.Stdout) {
		return
	}
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	// A failed connection still opens the window, so the frontend can say
	// what is wrong.
	cli, err := docker.Connect()
	if err != nil {
		log.Printf("docker: %v", err)
	} else {
		defer cli.Close()
	}

	// Without a config folder the Projects screen says so; the rest works.
	path, perr := scenarios.DefaultPath()
	if perr != nil {
		log.Printf("scenarios: %v", perr)
	}
	// Without it the switch for desktop notifications holds until Berth
	// quits.
	noticesPath, nerr := notices.DefaultPath()
	if nerr != nil {
		log.Printf("notifications: %v", nerr)
	}
	berth := NewApp(cli, err, desktop.New(), scenarios.NewStore(path), noticesPath)
	app := application.New(application.Options{
		Name:        "Berth",
		Description: "Lightweight desktop GUI for the Docker Engine",
		Services: []application.Service{
			application.NewServiceWithOptions(berth, application.ServiceOptions{MarshalError: marshalError}),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
	})

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Berth",
		Width:            1280,
		Height:           800,
		MinWidth:         960,
		MinHeight:        600,
		BackgroundColour: application.NewRGB(0x14, 0x16, 0x19),
		URL:              "/",
		// Files dropped on the page's drop target open as Open… does.
		EnableFileDrop: true,
	})
	berth.useWindow(app, window)

	sh := newShell(app, window, berth, trayIcon, version)
	berth.attach(func(name string, data any) { app.Event.Emit(name, data) }, sh.setTooltip)

	return app.Run()
}

// printVersion writes "berth <version>" to w and reports true when the
// arguments ask for --version, so main can exit before Wails starts.
func printVersion(args []string, w io.Writer) bool {
	for _, a := range args {
		if a == "--version" {
			fmt.Fprintf(w, "berth %s\n", version)
			return true
		}
	}
	return false
}
