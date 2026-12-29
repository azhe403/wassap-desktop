package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"wassap-desktop/internal/app"
	"wassap-desktop/internal/appdirs"
	"wassap-desktop/internal/config"
	"wassap-desktop/internal/updater"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var appIcon []byte

// version and commit are stamped at build time via -ldflags "-X main.version=... -X main.commit=...".
// A development build (no stamp) reports version "dev"; the auto updater never acts on it.
var version = "dev"
var commit = ""
var buildDate = "" // CI stamps this via -ldflags "-X main.buildDate=..." ; dev builds stay empty.

// shellUserDataPath returns a fresh user data folder for the Wails shell.
// WebView2 refuses to create a controller for a user data folder that is
// already in use, so a leftover engine process from a crashed run would break
// start-up. The folder name carries the process id so stale locks never block
// a restart. With the single-instance lock, concurrent runs are impossible;
// old run-* folders are harmless leftovers.
func shellUserDataPath(dirs appdirs.Dirs) string {
	return filepath.Join(dirs.Data, "wails-shell", fmt.Sprintf("run-%d", os.Getpid()))
}

func main() {
	for _, arg := range os.Args[1:] {
		if arg == "--version" || arg == "-v" {
			if commit == "" {
				fmt.Printf("wassap-desktop %s (dev)", version)
			} else {
				fmt.Printf("wassap-desktop %s (%s)", version, commit)
			}
			if buildDate != "" {
				fmt.Printf(" built %s", buildDate)
			}
			fmt.Println()
			os.Exit(0)
		}
	}

	// Internal relaunch helper used by the updater: wait for the previous
	// process to exit fully, then start the new binary with no arguments.
	// It never reaches wails.Run and never touches the single-instance lock.
	// (Runs before flag.Parse: Go's flag package would reject this flag.)
	if len(os.Args) == 3 && os.Args[1] == "--relaunch-after-update" {
		if pid, convErr := strconv.Atoi(os.Args[2]); convErr == nil {
			if waitErr := app.WaitForPID(pid); waitErr == nil {
				// Not os.Executable: on Linux it follows the file, which the
				// updater renames to .old-* while this process starts up.
				// The updater passes the executable's full path as argument 0.
				exe := os.Args[0]
				// Crash/power-loss between the apply renames leaves the exe
				// missing. The relauncher is the one process alive in that
				// window; restore the .old-* sibling before starting.
				if _, statErr := os.Stat(exe); os.IsNotExist(statErr) {
					restored, restoreErr := updater.RestoreExe(exe)
					switch {
					case restoreErr != nil:
						log.Printf("relaunch: restore of missing exe failed: %v", restoreErr)
						os.Exit(1)
					case !restored:
						log.Printf("relaunch: exe %s is missing and no .old-* sibling exists to restore", exe)
						os.Exit(1)
					default:
						log.Printf("relaunch: restored missing exe from .old-* before launch")
					}
				}
				if startErr := exec.Command(exe).Start(); startErr != nil {
					log.Printf("relaunch: cannot start %s: %v", exe, startErr)
					os.Exit(1)
				}
			} else {
				log.Printf("relaunch: %v", waitErr)
			}
		}
		os.Exit(0)
	}

	legacyFlag := flag.Bool("pecut1", false, "run in Pecut 1 legacy mode (single direct WhatsApp session)")
	flag.Parse()

	// Check environment variable or argument for legacy mode
	legacyMode := *legacyFlag
	for _, arg := range os.Args[1:] {
		if arg == "--pecut1" || arg == "-pecut1" || arg == "--legacy" {
			legacyMode = true
		}
	}

	// Resolve the application directories before wails.Run. WebView2 aborts
	// startup when its user data directory does not exist.
	dirs, err := appdirs.Resolve()
	if err != nil {
		log.Fatal(err)
	}
	if err := appdirs.Ensure(dirs); err != nil {
		log.Fatalf("cannot create application directories: %v", err)
	}

	// Mirror logs to a file as well as stderr so close-path diagnostics are
	// available even when the app is launched from a double-click. Append;
	// the file is regenerable cache content, mirroring what Ensure skips.
	if err := os.MkdirAll(dirs.Cache, 0o700); err != nil {
		log.Printf("log: cannot create cache dir %s: %v", dirs.Cache, err)
	}
	logPath := filepath.Join(dirs.Cache, "wassap-desktop.log")
	if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err != nil {
		log.Printf("log: cannot open %s, stderr only: %v", logPath, err)
	} else {
		log.SetOutput(io.MultiWriter(os.Stderr, f))
		log.Printf("log: started, writing to %s", logPath)
	}

	shell := app.New(dirs, legacyMode, app.VersionInfo{Version: version, Commit: commit, BuildDate: buildDate})

	// Wire the asset server:
	// In legacy mode, handler redirects 302 to web.whatsapp.com directly.
	// In Pecut 2 mode, assets are served so the test interface is displayed.
	hooks := app.WailsHooks(shell)
	assetOpts := &assetserver.Options{
		Assets:  assets,
		Handler: hooks.Handler,
	}

	title := "Wassap Desktop"
	width := 1020
	height := 720
	if legacyMode {
		title = "Wassap Desktop (Pecut 1 Legacy)"
		width = 1280
		height = 800
	}
	// Restore the saved window geometry: size (in Wails' logical 96-DPI
	// pixels) and the maximised state go through the window options before
	// creation; the position is applied from the geometry polling loop
	// (windowgeom_*.go) once the window is observable. App builds its own
	// config store; reading here must happen before wails.Run, and reads
	// are cheap.
	startState := options.Normal
	cfgStore := config.NewStore(filepath.Join(dirs.Config, "config.json"))
	if winState, wsErr := cfgStore.GetWindowState(); wsErr != nil {
		log.Printf("config: cannot load window state, using defaults: %v", wsErr)
	} else if winState != nil {
		if winState.Width >= 480 && winState.Height >= 400 {
			width, height = winState.Width, winState.Height
		}
		if winState.Maximised {
			startState = options.Maximised
		}
	}

	err = wails.Run(&options.App{
		Title:            title,
		Width:            width,
		Height:           height,
		MinWidth:         480,
		MinHeight:        400,
		WindowStartState: startState,
		BackgroundColour: &options.RGBA{R: 11, G: 20, B: 26, A: 255},
		AssetServer:      assetOpts,
		OnStartup: func(ctx context.Context) {
			// A development build must not become the launcher's target.
			if version != "dev" {
				app.InstallLauncher(appIcon)
			}
			hooks.Startup(ctx)
			app.StartTray(shell, appIcon)
		},
		OnDomReady:    hooks.DomReady,
		OnBeforeClose: hooks.BeforeClose,
		OnShutdown:    hooks.Shutdown,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "3f7f3db3-008c-4e3d-a134-0d66e741a2f1",
			OnSecondInstanceLaunch: hooks.SecondInstance,
		},
		Bind: []interface{}{
			shell,
		},
		Windows: &windows.Options{
			WebviewUserDataPath: shellUserDataPath(dirs),
		},
		Linux: &linux.Options{
			Icon:        appIcon, // X11 only; Wayland uses the launcher's icon
			ProgramName: app.WindowAppID,
			// Wails' default without these options, for wailsapp/wails#2977.
			WebviewGpuPolicy: linux.WebviewGpuPolicyNever,
		},
	})

	if err != nil {
		log.Fatal("Error:", err.Error())
	}
}
