package cmd

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/versionconstants"
	"github.com/ddev/ddev/pkg/webui"
	"github.com/stretchr/testify/require"
)

func TestLaunchGUIApp(t *testing.T) {
	if nodeps.IsWindows() {
		t.Skip("the stand-in apps are shell scripts")
	}
	dir := t.TempDir()
	app := func(name, body string) string {
		p := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0755))
		return p
	}

	err := launchGUIApp(app("fails", `echo "libwebkitgtk-6.0.so.4: cannot open shared object file" >&2; exit 127`), "")
	require.ErrorContains(t, err, "exit status 127")
	require.ErrorContains(t, err, "cannot open shared object file")

	// A second launch passes its arguments to the running app and exits.
	require.NoError(t, launchGUIApp(app("hands-off", "exit 0"), "my-project"))
	require.NoError(t, launchGUIApp(app("runs", "sleep 3"), "my-project"))
}

// In WSL2 too, an SSH session must not start the Windows app.
func TestNoDisplaySSH(t *testing.T) {
	t.Setenv("SSH_CONNECTION", "192.0.2.1 50000 192.0.2.2 22")
	require.Equal(t, "This is an SSH session", noDisplay())
	t.Setenv("DDEV_GUI_APP", "")
	exe, reason := findGUIApp()
	require.Empty(t, exe)
	require.Equal(t, "This is an SSH session", reason)
}

func TestStaleGUIReason(t *testing.T) {
	started := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	rec := desktopGUIRecord{Port: 1, Binary: "/opt/homebrew/Cellar/ddev/1.25.6/bin/ddev", Version: "v1.25.6", Started: started}
	before := started.Add(-time.Hour)

	require.Empty(t, staleGUIReason(rec, rec.Binary, rec.Version, before))
	require.Contains(t, staleGUIReason(rec, "/opt/homebrew/Cellar/ddev/1.25.7/bin/ddev", "v1.25.7", before),
		"still uses ddev v1.25.6 from /opt/homebrew/Cellar/ddev/1.25.6/bin/ddev. To use ddev v1.25.7 from /opt/homebrew/Cellar/ddev/1.25.7/bin/ddev")
	require.Contains(t, staleGUIReason(rec, rec.Binary, "v1.25.6-1-gabc", before), "still uses ddev v1.25.6. To use ddev v1.25.6-1-gabc")
	// A rebuild in place keeps the path and maybe the version.
	require.Contains(t, staleGUIReason(rec, rec.Binary, rec.Version, started.Add(time.Minute)), "from before it was replaced")
}

// A record counts only while its server answers on the port, and a
// second server leaves it alone while it does.
func TestLiveDesktopGUI(t *testing.T) {
	t.Setenv("DDEV_XDG_CONFIG_HOME", t.TempDir())
	listen := func() (net.Listener, int) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		return ln, ln.Addr().(*net.TCPAddr).Port
	}
	ln, port := listen()
	remove := recordDesktopGUI(port, "/Applications/DDEV.app")
	require.FileExists(t, desktopGUIRecordFile())
	rec, ok := liveDesktopGUI()
	require.True(t, ok)
	require.Equal(t, port, rec.Port)
	require.Equal(t, "/Applications/DDEV.app", rec.App)
	require.Empty(t, staleGUIReason(rec, selfBinary(), versionconstants.DdevVersion, selfModTime()), "the same ddev")

	// The short-lived server of a second launch.
	ln2, port2 := listen()
	removeSecond := recordDesktopGUI(port2, "/elsewhere/DDEV.app")
	rec, ok = liveDesktopGUI()
	require.True(t, ok)
	require.Equal(t, port, rec.Port, "the running server keeps its record")
	removeSecond()
	require.FileExists(t, desktopGUIRecordFile())
	require.NoError(t, ln2.Close())

	b, err := os.ReadFile(desktopGUIRecordFile())
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(desktopGUIRecordFile(), []byte(`{"port":`+strconv.Itoa(port)+`,"binary":"/elsewhere/ddev","version":"v0.0.1","started":"2026-12-14T10:00:00Z"}`), 0o644))
	rec, ok = liveDesktopGUI()
	require.True(t, ok)
	require.Contains(t, staleGUIReason(rec, selfBinary(), versionconstants.DdevVersion, selfModTime()), "still uses ddev v0.0.1 from /elsewhere/ddev. To use ddev "+versionconstants.DdevVersion)
	remove()
	require.FileExists(t, desktopGUIRecordFile(), "a record the server did not write stays")

	require.NoError(t, ln.Close())
	_, ok = liveDesktopGUI()
	require.False(t, ok, "nothing answers on the port")
	require.NoError(t, os.WriteFile(desktopGUIRecordFile(), b, 0o644))
	remove()
	require.NoFileExists(t, desktopGUIRecordFile())
}

// A second launch of the app gets a port of its own without taking over
// the one the running app's window uses.
func TestNewGUIServerKeepsRunningPort(t *testing.T) {
	t.Setenv("DDEV_XDG_CONFIG_HOME", t.TempDir())
	first, err := newGUIServer(0, true)
	require.NoError(t, err)
	serve(t, first)
	portFile := filepath.Join(globalconfig.GetGlobalDdevDir(), ".gui-port-desktop")
	b, err := os.ReadFile(portFile)
	require.NoError(t, err)
	require.Equal(t, strconv.Itoa(first.Port()), string(b))
	remove := recordDesktopGUI(first.Port(), "")
	t.Cleanup(remove)

	second, err := newGUIServer(0, true)
	require.NoError(t, err)
	serve(t, second)
	require.NotEqual(t, first.Port(), second.Port())
	b, err = os.ReadFile(portFile)
	require.NoError(t, err)
	require.Equal(t, strconv.Itoa(first.Port()), string(b))
}

func TestGUIAppLocation(t *testing.T) {
	p := filepath.FromSlash
	require.Equal(t, p("/Applications/DDEV.app"), guiAppLocation(p("/Applications/DDEV.app/Contents/MacOS/ddev-gui")))
	require.Equal(t, p("/usr/bin/ddev-gui"), guiAppLocation(p("/usr/bin/ddev-gui")))
}

// serve serves srv until the test ends, which closes its port.
func serve(t *testing.T, srv *webui.Server) {
	go func() { _ = srv.Serve() }()
	t.Cleanup(func() { _ = srv.Shutdown(context.Background()) })
}
