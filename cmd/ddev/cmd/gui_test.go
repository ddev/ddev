package cmd

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/versionconstants"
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

// A record counts only while its server answers on the port.
func TestStaleRunningGUI(t *testing.T) {
	t.Setenv("DDEV_XDG_CONFIG_HOME", t.TempDir())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := ln.Addr().(*net.TCPAddr).Port

	remove := recordDesktopGUI(port)
	require.FileExists(t, desktopGUIRecordFile())
	require.Empty(t, staleRunningGUI(), "the same ddev")

	b, err := os.ReadFile(desktopGUIRecordFile())
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(desktopGUIRecordFile(), []byte(`{"port":`+strconv.Itoa(port)+`,"binary":"/elsewhere/ddev","version":"v0.0.1","started":"2026-12-14T10:00:00Z"}`), 0o644))
	require.Contains(t, staleRunningGUI(), "still uses ddev v0.0.1 from /elsewhere/ddev. To use ddev "+versionconstants.DdevVersion)
	remove()
	require.FileExists(t, desktopGUIRecordFile(), "a record the server did not write stays")

	require.NoError(t, ln.Close())
	require.Empty(t, staleRunningGUI(), "nothing answers on the port")
	require.NoError(t, os.WriteFile(desktopGUIRecordFile(), b, 0o644))
	remove()
	require.NoFileExists(t, desktopGUIRecordFile())
}

func TestGUIAppLocation(t *testing.T) {
	require.Equal(t, "/Applications/DDEV.app", guiAppLocation("/Applications/DDEV.app/Contents/MacOS/ddev-gui"))
	require.Equal(t, "/usr/bin/ddev-gui", guiAppLocation("/usr/bin/ddev-gui"))
}
