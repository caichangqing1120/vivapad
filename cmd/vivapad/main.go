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
	plan := parseLaunchPlan(args, fileExistsOnDisk)
	if plan.help {
		if err := writeLaunchUsage(); err != nil {
			log.Fatal(err)
		}
		return
	}
	if plan.version {
		if err := writeLaunchOutput(launchVersion()); err != nil {
			log.Fatal(err)
		}
		return
	}
	independent := plan.newWindow
	if handled, err := runShellRegistrationCommand(plan, fileassociation.RegisterShell, fileassociation.Unregister); handled {
		if err != nil {
			log.Fatal(err)
		}
		return
	}
	layout, sessionPath, layoutErr := prepareStorageLayout()
	if layoutErr != nil {
		log.Printf("configuration migration unavailable: %v", layoutErr)
	}
	if (plan.readStdin || (len(plan.targets) == 0 && stdinIsPiped())) && !plan.formatJSON && !independent && !plan.wait {
		if tryStreamStdinToSingleInstance(layout.RuntimeDir, os.Stdin, "stdin (live)") {
			return
		}
	}
	var (
		piped          string
		pipedTruncated bool
		liveColdStdin  bool
	)
	stdinInput, stdinErr := resolveLaunchStdin(plan, os.Stdin)
	if stdinErr != nil {
		log.Printf("failed to read piped stdin: %v", stdinErr)
	}
	piped, pipedTruncated, liveColdStdin = stdinInput.piped, stdinInput.pipedTruncated, stdinInput.liveCold
	if sessionPath == "" {
		log.Printf("session storage unavailable")
	}
	if !independent && tryForwardSingleInstanceWait(layout.RuntimeDir, args, piped, pipedTruncated, plan.readStdin || piped != "", plan.wait) {
		return
	}
	if err := fileassociation.Register(); err != nil {
		log.Printf("file association registration unavailable: %v", err)
	}
	if runtime.GOOS != "darwin" {
		runtime.LockOSThread()
	}
	var canvas gfx.Canvas
	state := newStartupModelLayout(plan.paths(), layout, sessionPath, independent)
	stdinDoc := state.applyLaunchPlan(plan, piped, pipedTruncated)
	if plan.wait {
		state.registerColdStartWait(plan, stdinDoc)
		if len(state.launchWaiters) == 0 && plan.hasFileOperand() {
			log.Printf("could not open requested file: %s", state.notice)
			state.handleClosed()
			return
		}
	}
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
			state.noteWindow, state.noteIcon = window, config.Icon
			state.postBrowserResult = func(fn func()) {
				if !state.postToWindow(fn) {
					log.Print("could not queue browser result")
				}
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
					streamStdinToLocalApp(os.Stdin, "stdin (live)", state.postLaunchRequest)
				})
			}
			if !independent {
				// The event loop outlives this callback. handleClosed releases both registrations.
				if err := state.listenForLaunchRequests(layout.RuntimeDir); err != nil && !errors.Is(err, singleinstance.ErrAlreadyRunning) {
					log.Printf("single-instance forwarding unavailable: %v", err)
				}
				state.globalHotkeyAction = func() {
					if !state.postToWindow(func() {
						window.Show()
						state.activateScratchpadFromHotkey()
					}) {
						log.Print("could not queue scratchpad activation")
					}
				}
				state.syncGlobalHotkey()
				if state.hotkeyErr != nil {
					log.Printf("global hotkey registration failed: %v", state.hotkeyErr)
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

func (state *model) postToWindow(fn func()) bool {
	return state.delivery.Post(func() {
		if !state.closingAccepted {
			crashguard.Protect(fn)
		}
	})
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

const launchUsage = `Usage: vivapad [options] [--] [file[:line[:col]] | directory ...]
       vivapad --diff <left> <right>
       vivapad --merge <log1> <log2> [log3.gz ...]
       vivapad --register-shell | --unregister-shell
       vivapad -h | --help
       vivapad -V | --version

Options:
  --diff              Open two files side by side in Compare view
  --merge             Merge multiple .log / .gz files into one timestamped timeline
  --json              Pretty-print opened JSON or piped stdin
  --new-window        Start an independent VivaPad window (any argument position)
  -w, --wait          Wait until the opened tab/diff closes or the window exits
  --register-shell    Register Windows Explorer context menu and Open With types
  --unregister-shell  Remove Windows Explorer context menu and Open With registration
  -                   Stream piped standard input into an auto-following scratch tab

Open files in the active VivaPad window (or start one). Directories open as a
folder workspace; a non-existent path whose parent directory exists opens a new
tab bound to that path. With no arguments, reopen the previous session if
available. Use -- before a filename starting with '-' to open it literally.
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
