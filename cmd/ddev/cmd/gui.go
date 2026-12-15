package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/interrupt"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/output"
	"github.com/ddev/ddev/pkg/util"
	"github.com/ddev/ddev/pkg/versionconstants"
	"github.com/ddev/ddev/pkg/webui"
	"github.com/spf13/cobra"
)

// GUICmd opens the experimental DDEV app, or the web UI in a browser.
var GUICmd = &cobra.Command{
	Use:     "gui [project]",
	Aliases: []string{"dashboard"},
	// The window or page shows a Docker error itself, so it opens without Docker.
	Annotations: map[string]string{NoDockerCommand: "true"},
	Short:       "Open the experimental DDEV app, or the web UI in a browser",
	Long: `Open the experimental DDEV app, a graphical interface with the features of
'ddev tui': start, stop, and delete projects, follow their logs, manage
add-ons and snapshots, and toggle Xdebug and XHGui.

Without the app, or with --browser, the same interface opens in the browser.
It listens on 127.0.0.1 only. The URL it prints includes an access token;
keep it private, since anyone with it can control your projects.

A project name, or the project in the current directory, is selected.`,
	Example: `ddev gui
ddev gui my-project
ddev gui --browser
ddev gui --browser --port 8765 --no-open`,
	Args:              cobra.MaximumNArgs(1),
	ValidArgsFunction: ddevapp.GetProjectNamesFunc("all", 1),
	Run: func(cmd *cobra.Command, args []string) {
		browser, _ := cmd.Flags().GetBool("browser")
		port, _ := cmd.Flags().GetInt("port")
		noOpen, _ := cmd.Flags().GetBool("no-open")
		desktop, _ := cmd.Flags().GetBool("desktop")

		if desktop {
			serveGUI(port, true, true, "")
			return
		}
		if !browser && (cmd.Flags().Changed("port") || noOpen) {
			util.Failed("--port and --no-open apply only with --browser")
		}
		project := ""
		if len(args) > 0 {
			app, err := ddevapp.GetActiveApp(args[0])
			if err != nil {
				util.Failed("Unable to find project %s: %v", args[0], err)
			}
			project = app.Name
		} else if app, err := ddevapp.GetActiveApp(""); err == nil {
			project = app.Name
		}

		if !browser {
			exe, reason := findGUIApp()
			if exe != "" {
				// A running app takes over the launch and keeps the ddev
				// it started with, so it is the app that shows the window.
				where, stale := guiAppLocation(exe), ""
				if rec, ok := liveDesktopGUI(); ok {
					if rec.App != "" {
						where = rec.App
					}
					stale = staleGUIReason(rec, selfBinary(), versionconstants.DdevVersion, selfModTime())
				}
				err := launchGUIApp(exe, project)
				if err == nil {
					output.UserOut.Printf("Opened the DDEV app (experimental) at %s. Use 'ddev gui --browser' for the web UI.", where)
					if stale != "" {
						util.Warning("%s", stale)
					}
					return
				}
				reason = fmt.Sprintf("The DDEV app %s did not start: %v", exe, err)
			}
			util.Warning("%s\nThe DDEV web UI opens in your browser instead.", reason)
		}
		serveGUI(port, noOpen, false, project)
	},
}

// serveGUI serves the web UI until Ctrl+C. With desktop, it is the server
// that the DDEV app shows in its window, and it stops when stdin closes.
func serveGUI(port int, noOpen bool, desktop bool, project string) {
	// Hooks print to this terminal; the subcommands the web UI runs, such
	// as start, still run theirs.
	ddevapp.SkipHooks = true
	srv, err := newGUIServer(port, desktop)
	if err != nil {
		util.Failed("Unable to start the DDEV web UI: %v", err)
	}
	if desktop {
		// The app passes its version and location, which About shows.
		srv.SetDesktop(os.Getenv("DDEV_GUI_APP_VERSION"), os.Getenv("DDEV_GUI_APP_PATH"))
		srv.StopWithStdin()
		defer recordDesktopGUI(srv.Port(), os.Getenv("DDEV_GUI_APP_PATH"))()
	}
	unregister := interrupt.OnInterrupt(func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})
	defer unregister()

	launch := srv.URL()
	if project != "" {
		launch += "#project=" + url.QueryEscape(project)
	}
	if desktop {
		// The app reads the URL, and shows the rest of the output if
		// ddev gui stops, so the banner would only add noise there.
		output.UserOut.Printf("%s", launch)
	} else {
		output.UserOut.Printf("DDEV web UI (experimental) is at\n\n    %s\n\nKeep this URL private: its token gives control of your projects. Press Ctrl+C to stop.", launch)
	}
	if !noOpen && noDisplay() == "" {
		// Some openers wait until the browser exits.
		go func() {
			if err := util.OpenTarget(launch); err != nil {
				util.Warning("Unable to open a browser: %v", err)
			}
		}()
	}
	if err := srv.Serve(); err != nil {
		util.Failed("DDEV web UI failed: %v", err)
	}
}

// newGUIServer listens on port, or else on the port used last time, so
// the page keeps its origin, and with it the choices it keeps in
// localStorage, such as the editor. On Windows the app's window loads the
// page from this port. A port that is taken gives way to a free one.
func newGUIServer(port int, desktop bool) (*webui.Server, error) {
	if port != 0 {
		return webui.New(port)
	}
	name := ".gui-port-browser"
	if desktop {
		name = ".gui-port-desktop"
	}
	file := filepath.Join(globalconfig.GetGlobalDdevDir(), name)
	last := 0
	if b, err := os.ReadFile(file); err == nil {
		if last, err = strconv.Atoi(strings.TrimSpace(string(b))); err == nil && last > 0 {
			if srv, err := webui.New(last); err == nil {
				return srv, nil
			}
		}
	}
	srv, err := webui.New(0)
	if err != nil {
		return nil, err
	}
	// A second launch of the app runs a server of its own until it hands
	// off to the running app, which keeps the port.
	if desktop && last > 0 {
		if rec, ok := liveDesktopGUI(); ok && rec.Port == last {
			return srv, nil
		}
	}
	if err := os.WriteFile(file, []byte(strconv.Itoa(srv.Port())), 0o644); err != nil {
		util.Debug("Unable to keep the web UI's port: %v", err)
	}
	return srv, nil
}

// desktopGUIRecord describes the running `ddev gui --desktop`, so that
// `ddev gui` can tell when the running app serves a different ddev.
type desktopGUIRecord struct {
	Port    int       `json:"port"`
	Binary  string    `json:"binary"`
	Version string    `json:"version"`
	Started time.Time `json:"started"`
	// App is the DDEV app that started the server.
	App string `json:"app,omitempty"`
}

func desktopGUIRecordFile() string {
	return filepath.Join(globalconfig.GetGlobalDdevDir(), ".gui-desktop.json")
}

// selfBinary is this ddev, with symlinks resolved.
func selfBinary() string {
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved
	}
	return self
}

// selfModTime is when this ddev was last built or installed.
func selfModTime() time.Time {
	if fi, err := os.Stat(selfBinary()); err == nil {
		return fi.ModTime()
	}
	return time.Time{}
}

// liveDesktopGUI returns the record of the running `ddev gui --desktop`.
// A record left by a server that crashed answers on no port.
func liveDesktopGUI() (desktopGUIRecord, bool) {
	var rec desktopGUIRecord
	b, err := os.ReadFile(desktopGUIRecordFile())
	if err != nil || json.Unmarshal(b, &rec) != nil || rec.Port == 0 {
		return rec, false
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(rec.Port)), 500*time.Millisecond)
	if err != nil {
		return rec, false
	}
	_ = conn.Close()
	return rec, true
}

// recordDesktopGUI writes the record for the server on port, started by
// the app at appPath, and returns the func that removes it. A second launch
// of the app runs a server only until it hands off to the running app, so
// a record whose server still answers stays.
func recordDesktopGUI(port int, appPath string) func() {
	if rec, ok := liveDesktopGUI(); ok && rec.Port != port {
		return func() {}
	}
	rec := desktopGUIRecord{Port: port, Binary: selfBinary(), Version: versionconstants.DdevVersion, Started: time.Now(), App: appPath}
	b, _ := json.Marshal(rec)
	file := desktopGUIRecordFile()
	if err := os.WriteFile(file, b, 0o644); err != nil {
		util.Debug("Unable to record the desktop web UI: %v", err)
		return func() {}
	}
	return func() {
		if cur, err := os.ReadFile(file); err == nil && string(cur) == string(b) {
			_ = os.Remove(file)
		}
	}
}

// staleGUIReason compares the running server's record with this ddev, at
// binary with version, last built or installed at modTime, and returns a
// warning when they differ, or "".
func staleGUIReason(rec desktopGUIRecord, binary, version string, modTime time.Time) string {
	var why string
	switch {
	case rec.Binary != binary:
		why = fmt.Sprintf("ddev %s from %s", rec.Version, rec.Binary)
	case rec.Version != version:
		why = "ddev " + rec.Version
	case modTime.After(rec.Started):
		why = fmt.Sprintf("the copy of %s from before it was replaced at %s", binary, modTime.Format(time.DateTime))
	default:
		return ""
	}
	return fmt.Sprintf("The DDEV app was already running, and it still uses %s. To use ddev %s from %s, quit the DDEV app from its tray or its More actions menu, and run 'ddev gui' again.", why, version, binary)
}

// guiAppLocation is the app as a person sees it: DDEV.app on macOS.
func guiAppLocation(exe string) string {
	if macOS := filepath.Dir(exe); filepath.Base(macOS) == "MacOS" {
		if bundle := filepath.Dir(filepath.Dir(macOS)); filepath.Ext(bundle) == ".app" {
			return bundle
		}
	}
	return exe
}

// findGUIApp returns the DDEV app's executable, or why there is none.
// $DDEV_GUI_APP names it; otherwise the app is looked for next to this
// ddev, where packages and 'ddev utility download-ddev' put it, then where
// installers put it.
func findGUIApp() (exe string, reason string) {
	if e := os.Getenv("DDEV_GUI_APP"); e != "" {
		if nodeps.IsMacOS() && filepath.Ext(e) == ".app" {
			e = filepath.Join(e, "Contents", "MacOS", "ddev-gui")
		}
		if !fileutil.FileExists(e) {
			return "", fmt.Sprintf("DDEV_GUI_APP names %s, which does not exist", e)
		}
		return e, ""
	}
	if reason := noDisplay(); reason != "" {
		return "", reason
	}
	if nodeps.IsWSL2() {
		if exe := windowsAppFromWSL2(); exe != "" {
			return exe, ""
		}
		return "", "The DDEV app for Windows, ddev-gui.exe, was not found on the Windows PATH or in %LOCALAPPDATA%\\Programs\\DDEV"
	}
	dir := ""
	if self, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(self); err == nil {
			self = resolved
		}
		dir = filepath.Dir(self)
	}
	var candidates []string
	if nodeps.IsMacOS() {
		home, _ := os.UserHomeDir()
		for _, d := range []string{dir, "/Applications", filepath.Join(home, "Applications")} {
			candidates = append(candidates, filepath.Join(d, "DDEV.app", "Contents", "MacOS", "ddev-gui"))
		}
	} else {
		name := "ddev-gui"
		if nodeps.IsWindows() {
			name += ".exe"
		}
		candidates = append(candidates, filepath.Join(dir, name))
		if p, err := exec.LookPath(name); err == nil {
			candidates = append(candidates, p)
		}
	}
	for _, c := range candidates {
		if fileutil.FileExists(c) {
			return c, ""
		}
	}
	return "", fmt.Sprintf("The DDEV app was not found next to %s", filepath.Join(dir, "ddev"))
}

// noDisplay returns why no window can open here, or "".
func noDisplay() string {
	switch {
	case os.Getenv("SSH_CONNECTION") != "":
		return "This is an SSH session"
	// WSL2 opens Windows apps and browsers, also without WSLg.
	case nodeps.IsWSL2():
		return ""
	case nodeps.IsLinux() && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "":
		return "There is no graphical session (DISPLAY and WAYLAND_DISPLAY are unset)"
	}
	return ""
}

// windowsAppFromWSL2 returns the Windows DDEV app as WSL2 sees it: on the
// Windows PATH, which the installer extends, or in its install directory.
// The Windows app shows the projects of ddev in a WSL2 distro.
func windowsAppFromWSL2() string {
	const name = "ddev-gui.exe"
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	out, err := exec.Command("cmd.exe", "/c", "echo %LOCALAPPDATA%").Output()
	localAppData := strings.TrimRight(string(out), "\r\n")
	if err != nil || localAppData == "" || strings.Contains(localAppData, "%") {
		return ""
	}
	dir, err := exec.Command("wslpath", "-u", localAppData).Output()
	if err != nil {
		return ""
	}
	p := filepath.Join(strings.TrimRight(string(dir), "\r\n"), "Programs", "DDEV", name)
	if !fileutil.FileExists(p) {
		return ""
	}
	return p
}

// guiStartupWait is how long launchGUIApp watches the app for a failed
// start, such as a missing WebKitGTK library, which ends it at once.
const guiStartupWait = 1500 * time.Millisecond

// launchGUIApp starts the DDEV app, which runs this ddev. A running app
// takes the arguments of the new one, shows its window, and selects the
// project, so the new one exits with status 0.
func launchGUIApp(exe string, project string) error {
	var args []string
	// From WSL2, the Windows app runs the ddev on this distro's login PATH.
	windowsFromWSL2 := nodeps.IsWSL2() && strings.EqualFold(filepath.Ext(exe), ".exe")
	if distro := os.Getenv("WSL_DISTRO_NAME"); windowsFromWSL2 && distro != "" {
		args = append(args, "--wsl-distro", distro)
	}
	if project != "" {
		args = append(args, "--project", project)
	}
	c := exec.Command(exe, args...)
	if self, err := os.Executable(); err == nil && !windowsFromWSL2 {
		c.Env = append(os.Environ(), "DDEV_BINARY="+self)
	}
	// Its stderr goes to a file, not a pipe: a Go program dies when it writes
	// to a pipe whose reader has exited. Windows cannot remove the file while
	// the app holds it, so there the app's output is not kept.
	var errFile *os.File
	if !nodeps.IsWindows() {
		f, err := os.CreateTemp("", "ddev-gui-*.log")
		if err != nil {
			return err
		}
		defer func() {
			_ = f.Close()
			_ = os.Remove(f.Name())
		}()
		errFile, c.Stderr = f, f
	}
	// Its own process group keeps Ctrl+C in this terminal from reaching it.
	setProcessGroupAttr(c)
	if err := c.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- c.Wait() }()
	select {
	case <-time.After(guiStartupWait):
		return nil
	case err := <-exited:
		if err == nil || errFile == nil {
			return err
		}
		out, _ := os.ReadFile(errFile.Name())
		lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(out), "\r\n", "\n")), "\n")
		if len(lines) > 5 {
			lines = lines[len(lines)-5:]
		}
		if msg := strings.Join(lines, "\n"); msg != "" {
			return fmt.Errorf("%w\n%s", err, msg)
		}
		return err
	}
}

func registerGUICmd() {
	GUICmd.Flags().Bool("browser", false, "Open the web UI in the browser instead of the DDEV app")
	GUICmd.Flags().Int("port", 0, "With --browser, the port to listen on at 127.0.0.1; a free port is chosen when 0")
	GUICmd.Flags().Bool("no-open", false, "With --browser, print the URL without opening a browser")
	// The DDEV app runs `ddev gui --desktop` and shows it in its window.
	GUICmd.Flags().Bool("desktop", false, "Serve the web UI for the DDEV app's window")
	_ = GUICmd.Flags().MarkHidden("desktop")
	RootCmd.AddCommand(GUICmd)
}
