package main

import (
	"errors"
	"log"
	"os"
	"runtime"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"vivapad/internal/crashguard"
	"vivapad/internal/extension"
	"vivapad/internal/fileassociation"
	"vivapad/internal/globalhotkey"
	"vivapad/internal/printing"
	"vivapad/internal/privilegedsave"
	"vivapad/internal/singleinstance"
)

func init() {
	// Go runs init on the startup thread; Cocoa needs main to stay on it.
	if runtime.GOOS == "darwin" {
		runtime.LockOSThread()
	}
}

func main() {
	args := os.Args[1:]
	if handled, err := privilegedsave.HandleCommandLine(args); handled {
		if err != nil {
			log.Fatal(err)
		}
		return
	}
	if handled, err := extension.HandleCommandLine(args); handled {
		if err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(args) > 0 && args[0] == administratorLaunchFlag {
		if err := launchVivaPadAdminWindow(args[1:]...); err != nil {
			log.Fatal(err)
		}
		return
	}
	independent := len(args) >= 1 && args[0] == newWindowFlag
	if independent {
		args = args[1:]
	}
	plan := parseLaunchPlan(args, fileExistsOnDisk)
	if plan.help {
		if err := writeLaunchUsage(); err != nil {
			log.Fatal(err)
		}
		return
	}
	if handled, err := runShellRegistrationCommand(plan, fileassociation.RegisterShell, fileassociation.Unregister); handled {
		if err != nil {
			log.Fatal(err)
		}
		return
	}
	liveColdStdin := false
	if (plan.readStdin || (len(plan.targets) == 0 && stdinIsPiped())) && !plan.formatJSON && !independent {
		sessionPath, _ := defaultSessionPath()
		if tryStreamStdinToSingleInstance(sessionPath, os.Stdin, "stdin (live)") {
			return
		}
	}
	var (
		piped          string
		pipedTruncated bool
	)
	if plan.readStdin && !plan.formatJSON {
		liveColdStdin = true
	} else if plan.readStdin || (len(plan.targets) == 0 && stdinIsPiped()) {
		var stdinErr error
		piped, pipedTruncated, stdinErr = readPipedStdin(os.Stdin, maxPipedStdinBytes)
		if stdinErr != nil {
			log.Printf("failed to read piped stdin: %v", stdinErr)
		}
	}
	sessionPath, err := defaultSessionPath()
	if err != nil {
		log.Printf("session storage unavailable: %v", err)
	}
	if !independent && tryForwardSingleInstance(sessionPath, args, piped, pipedTruncated, plan.readStdin || piped != "") {
		return
	}
	if err := fileassociation.Register(); err != nil {
		log.Printf("file association registration unavailable: %v", err)
	}
	if runtime.GOOS != "darwin" {
		runtime.LockOSThread()
	}
	var canvas gfx.Canvas
	state := newStartupModelMode(plan.paths(), sessionPath, independent)
	state.applyLaunchPlan(plan, piped, pipedTruncated)
	defer privilegedsave.CloseSession()
	state.systemLanguages = app.PreferredLanguages
	state.resolveInterfaceLanguage()
	config := newNativeConfig(state)
	var runErr error
	crashguard.Protect(func() {
		runErr = app.RunApplication(func(application *app.Application) error {
			window, err := state.openPrimaryWindow(application, config, &canvas)
			if err != nil {
				return err
			}
			state.closeWindow = func() { config.OnCloseRequest(window.Close) }
			state.bindWindowModeControls(window)
			state.postBrowserResult = func(fn func()) {
				application.Post(func() { crashguard.Protect(fn) })
			}
			state.saveSessionPicker = app.SaveFileWithCheckbox
			state.printJob = func(job printing.Job) (int, error) {
				doc := state.paneDocument(state.activePane)
				now := state.clock()
				variables := printing.PageVariables{
					ShortDate: now.Format("1/2/06"), LongDate: now.Format("Monday, January 2, 2006"), Time: now.Format("3:04 PM"),
					NPP: state.runVariables(doc),
				}
				return printing.Execute(job, float64(state.paneFontSize(state.activePane)), state.tabWidth, variables, state.syntax.Highlight)
			}
			application.OnOpenFile(func(path string) {
				crashguard.Protect(func() { state.queueSystemDocument(path) })
			})
			if liveColdStdin {
				crashguard.Go(func() {
					streamStdinToLocalApp(os.Stdin, "stdin (live)", func(req singleinstance.LaunchRequest) bool {
						if state.closingAccepted {
							return false
						}
						application.Post(func() {
							crashguard.Protect(func() { state.applyIncomingLaunchRequest(req) })
						})
						return true
					})
				})
			}
			if !independent {
				if endpoint := singleInstanceEndpoint(sessionPath); endpoint != "" {
					if ipcServer, ipcErr := singleinstance.Listen(endpoint, func(req singleinstance.LaunchRequest) {
						application.Post(func() {
							crashguard.Protect(func() { state.applyIncomingLaunchRequest(req) })
						})
					}); ipcErr == nil {
						defer ipcServer.Close()
					}
				}
				if hkHandle, regErr := globalhotkey.Register(globalhotkey.DefaultShortcut, func() {
					application.Post(func() {
						crashguard.Protect(func() {
							window.Show()
							state.activateScratchpadFromHotkey()
						})
					})
				}); regErr == nil && hkHandle != nil {
					state.globalHotkeyHandle = hkHandle
					defer func() {
						_ = hkHandle.Close()
						state.globalHotkeyHandle = nil
					}()
				}
				if state.autoUpdate {
					state.startAutomaticUpdates(5 * time.Second)
				} else if state.autoCheckUpdates {
					state.startUpdateAtLaunch()
				}
			}
			return nil
		})
	})
	if runErr != nil {
		log.Fatal(runErr)
	}
}

func (state *model) openPrimaryWindow(application *app.Application, config app.Config, canvas *gfx.Canvas) (*app.Window, error) {
	return state.openPrimaryWindowWith(application, func() (*app.Window, error) {
		return application.OpenWindow(config, canvas)
	}, state.syncNativeMenuBar)
}

func (state *model) openPrimaryWindowWith(application *app.Application, open func() (*app.Window, error), syncMenu func()) (*app.Window, error) {
	state.application = application
	// Pre-sync before OpenWindow so frame 1 paints with the merged macOS titlebar
	// layout without flashing an in-window menu bar.
	if syncMenu != nil {
		syncMenu()
	}
	window, err := open()
	if err != nil {
		return nil, err
	}
	// Re-install the native menu bar AFTER the first OpenWindow returns: on macOS,
	// Viva's first OpenWindow calls viva_install_main_menu, which resets NSApp.mainMenu
	// back to only [App, Window] and captures viva_application_name.
	if syncMenu != nil {
		syncMenu()
	}
	return window, nil
}

func (state *model) bindWindowModeControls(window *app.Window) {
	state.requestFullscreen = window.SetFullscreen
	state.requestAlwaysOnTop = window.SetAlwaysOnTop
	state.requestDecoration = func(decorated bool, done func(error)) error {
		state.postIt.retainedNativeFrame = false
		err := window.SetDecorated(decorated, done)
		if err != nil && state.customTitlebar && errors.Is(err, app.ErrUnsupported) {
			state.postIt.retainedNativeFrame = !decorated
			if done != nil {
				done(nil)
			}
			return nil
		}
		return err
	}
}

const launchUsage = `Usage: vivapad [options] [--] [file[:line[:col]] ...]
       vivapad --diff <left> <right>
       vivapad --merge <log1> <log2> [log3.gz ...]
       vivapad --register-shell | --unregister-shell
       vivapad -h | --help

Options:
  --diff              Open two files side by side in Compare view
  --merge             Merge multiple .log / .gz files into one timestamped timeline
  --json              Pretty-print opened JSON or piped stdin
  --new-window        Start an independent VivaPad window
  --register-shell    Register Windows Explorer context menu and Open With types
  --unregister-shell  Remove Windows Explorer context menu and Open With registration
  -                   Stream piped standard input into an auto-following scratch tab

Open files in the active VivaPad window (or start one). With no arguments,
reopen the previous session if available. Use -- before a filename starting
with '-' to open it literally.
`

func parseLaunchArguments(args []string) (paths []string, help bool) {
	if len(args) != 0 {
		switch args[0] {
		case "-h", "--help":
			return nil, true
		case "--":
			return args[1:], false
		}
	}
	return args, false
}

func newNativeConfig(state *model) app.Config {
	state.requestLinuxComposition = runtime.GOOS == "linux"
	config := newConfig(state)
	config.TitlebarHeight = customTitlebarHeightFor(state, true)
	return wrapConfigWithCrashGuard(config)
}
