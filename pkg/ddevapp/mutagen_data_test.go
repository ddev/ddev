package ddevapp_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ddev/ddev/pkg/config/types"
	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/testcommon"
	"github.com/ddev/ddev/pkg/util"
	"github.com/stretchr/testify/require"
)

// mutagenIn runs mutagen against the daemon of dataDir, without starting one.
func mutagenIn(mutagen string, dataDir string, args ...string) (string, error) {
	c := exec.HostCommand(mutagen, args...)
	c.Env = append(c.Env, "MUTAGEN_DATA_DIRECTORY="+dataDir, "MUTAGEN_DISABLE_AUTOSTART=1")
	out, err := c.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// requireSessions checks each session in dataDir, as "name" or "name paused".
func requireSessions(t *testing.T, dataDir string, want ...string) {
	t.Helper()
	out, err := mutagenIn(globalconfig.GetMutagenPath(), dataDir, "sync", "list", "--template", `{{range .}}{{.Name}}{{if .Paused}} paused{{end}},{{end}}`)
	require.NoError(t, err, "no daemon for %s: %s", dataDir, out)
	require.ElementsMatch(t, want, strings.FieldsFunc(out, func(r rune) bool { return r == ',' }), "wrong sessions in %s", dataDir)
}

// startMutagenProject starts a small PHP project with Mutagen.
func startMutagenProject(t *testing.T) *ddevapp.DdevApp {
	t.Helper()
	dir := testcommon.CreateTmpDir("mut")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.php"), []byte("<?php\n"), 0644))
	app, err := ddevapp.NewApp(dir, false)
	require.NoError(t, err)
	app.Name = "mut-" + strings.ToLower(util.RandString(6))
	app.Type = nodeps.AppTypePHP
	app.SetPerformanceMode(types.PerformanceModeMutagen)
	require.NoError(t, app.WriteConfig())
	t.Cleanup(func() {
		if t.Failed() {
			logMutagenDiagnostics(t)
		}
		require.NoError(t, app.Stop(true, false))
		ddevapp.StopMutagenDaemon("")
		_ = os.RemoveAll(dir)
	})
	require.NoError(t, app.Start())
	return app
}

func webExec(t *testing.T, app *ddevapp.DdevApp, cmd string) string {
	t.Helper()
	stdout, stderr, err := app.Exec(&ddevapp.ExecOpts{Cmd: cmd})
	require.NoError(t, err, "'%s' failed: stdout=%s stderr=%s", cmd, stdout, stderr)
	return stdout
}

// requireSynced checks for exactly these files on both sides.
func requireSynced(t *testing.T, app *ddevapp.DdevApp, want ...string) {
	t.Helper()
	require.NoError(t, app.MutagenSyncFlush())
	requireMutagenStatus(t, app, "ok")
	want = append(want, "index.php")
	slices.Sort(want)
	entries, err := os.ReadDir(app.AppRoot)
	require.NoError(t, err)
	var onHost []string
	for _, e := range entries {
		if e.Name() != ".ddev" {
			onHost = append(onHost, e.Name())
		}
	}
	require.Equal(t, want, onHost, "wrong files on the host")
	require.Equal(t, want, strings.Fields(webExec(t, app, "LC_ALL=C ls")), "wrong files in the web container")
}

func volumeSignature(t *testing.T, app *ddevapp.DdevApp) string {
	t.Helper()
	signature, err := ddevapp.GetMutagenVolumeLabel(app)
	require.NoError(t, err)
	return signature
}

// TestMutagenLegacyMigration tests the upgrade from before v1.26.0 in a temporary home.
func TestMutagenLegacyMigration(t *testing.T) {
	// Windows locks files differently, and one macOS provider is enough
	if !nodeps.IsWindows() && !dockerutil.IsOrbStack() {
		testcommon.SkipUnlessDefaultEnvironment(t)
	}
	// The docker CLI that Mutagen runs finds its config in the home directory
	if os.Getenv("DOCKER_CONFIG") == "" {
		t.Setenv("DOCKER_CONFIG", filepath.Join(util.GetHomeDir(), ".docker"))
	}
	home := testcommon.CopyGlobalDdevDir(t)
	t.Cleanup(func() { testcommon.ResetGlobalDdevDir(t, home) })
	require.NoError(t, os.Rename(filepath.Join(home, "ddev"), filepath.Join(home, ".ddev")))
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("DDEV_XDG_CONFIG_HOME", "")
	dataDir := globalconfig.GetMutagenDataDirectory()
	require.Equal(t, filepath.Join(home, ".ddev", ".mutagen_data"), dataDir)
	legacy := globalconfig.GetLegacyMutagenDataDirectory()

	app := startMutagenProject(t)
	name := ddevapp.MutagenSyncName(app.Name)
	signature := volumeSignature(t, app)
	// stopAndRetry retries f, because Windows locks the files of a daemon that is still exiting
	stopAndRetry := func(f func() error) {
		t.Helper()
		ddevapp.StopMutagenDaemon("")
		require.Eventually(t, func() bool { return f() == nil }, 10*time.Second, 100*time.Millisecond)
	}
	moveToLegacy := func() {
		t.Helper()
		stopAndRetry(func() error { return os.Rename(dataDir, legacy) })
	}
	startDaemon := func(dir string) {
		t.Helper()
		t.Setenv("MUTAGEN_DATA_DIRECTORY", dir)
		out, err := exec.RunHostCommand(globalconfig.GetMutagenPath(), "sync", "list")
		require.NoError(t, err, out)
	}

	// Running project, and a Mutagen command that ran before the migration
	require.NoError(t, os.WriteFile(filepath.Join(app.AppRoot, "deleted-later"), nil, 0644))
	requireSynced(t, app, "deleted-later")
	moveToLegacy()
	webExec(t, app, "touch from-container")
	startDaemon(legacy)
	startDaemon(dataDir)
	requireSessions(t, legacy, name)
	requireSessions(t, dataDir)
	ddevapp.MigrateLegacyMutagenData()
	require.NoDirExists(t, legacy)
	requireSessions(t, dataDir, name)
	requireSynced(t, app, "deleted-later", "from-container")

	// Stopped project
	require.NoError(t, app.Stop(false, false))
	moveToLegacy()
	require.NoError(t, os.Remove(filepath.Join(app.AppRoot, "deleted-later")))
	require.NoError(t, app.Start())
	require.NoDirExists(t, legacy)
	requireSynced(t, app, "from-container")
	require.Equal(t, signature, volumeSignature(t, app), "the project was synced from scratch")

	// A downgrade and a second upgrade leave sessions in both directories
	stopAndRetry(func() error {
		_ = os.RemoveAll(legacy)
		return fileutil.CopyDir(dataDir, legacy)
	})
	startDaemon(legacy)
	// resume waits until the daemon has connected
	out, err := mutagenIn(globalconfig.GetMutagenPath(), legacy, "sync", "resume", name)
	require.NoError(t, err, out)
	webExec(t, app, "touch last-second")
	stderr := util.CaptureUserErr()
	ddevapp.MigrateLegacyMutagenData()
	require.Contains(t, stderr(), "run `ddev restart` for each: "+name)
	require.FileExists(t, filepath.Join(app.AppRoot, "last-second"))
	require.NoDirExists(t, legacy)
	requireSynced(t, app, "from-container", "last-second")
	requireSessions(t, dataDir, name)

	// Web container and volume removed by hand, then a start from another global directory
	web, err := ddevapp.GetContainer(app, "web")
	require.NoError(t, err)
	require.NoError(t, dockerutil.RemoveContainer(web.ID))
	require.NoError(t, dockerutil.RemoveVolume(ddevapp.GetMutagenVolumeName(app)))
	t.Setenv("DDEV_XDG_CONFIG_HOME", filepath.Join(home, "custom"))
	globalconfig.EnsureGlobalConfig()
	customDataDir := globalconfig.GetMutagenDataDirectory()
	t.Cleanup(func() { ddevapp.StopMutagenDaemon(customDataDir) })
	require.NoError(t, app.Start())
	requireSynced(t, app, "from-container", "last-second")
	requireSessions(t, dataDir)
	requireSessions(t, customDataDir, name)
}

// TestMutagenOtherGlobalDir tests that two global directories never sync one project at once.
func TestMutagenOtherGlobalDir(t *testing.T) {
	testcommon.SkipUnlessDefaultEnvironment(t)
	dirA := testcommon.CopyGlobalDdevDir(t)
	t.Cleanup(func() { testcommon.ResetGlobalDdevDir(t, dirA) })
	config := globalconfig.DdevGlobalConfig
	dataA := globalconfig.GetMutagenDataDirectory()
	mutagenA := globalconfig.GetMutagenPath()

	dirB := testcommon.CreateTmpDir("HomeB_")
	dataB := filepath.Join(dirB, "ddev", ".mutagen_data")
	t.Cleanup(func() {
		_, _ = mutagenIn(mutagenA, dataB, "daemon", "stop")
		_ = os.RemoveAll(dirB)
	})
	use := func(dir string) {
		t.Helper()
		t.Setenv("DDEV_XDG_CONFIG_HOME", dir)
		globalconfig.EnsureGlobalConfig()
		require.Equal(t, filepath.Join(dir, "ddev", ".mutagen_data"), globalconfig.GetMutagenDataDirectory())
	}

	app := startMutagenProject(t)
	name := ddevapp.MutagenSyncName(app.Name)
	requireSessions(t, dataA, name)

	// Start from B, which has no Mutagen yet, while A's daemon isn't running
	ddevapp.StopMutagenDaemon("")
	webExec(t, app, "touch from-container")
	use(dirB)
	require.NoError(t, globalconfig.WriteGlobalConfig(config))
	use(dirB)
	require.NoError(t, app.Start())
	requireSynced(t, app, "from-container")
	requireSessions(t, dataB, name)
	_, err := mutagenIn(mutagenA, dataA, "sync", "list")
	require.Error(t, err, "A's daemon still runs, from B's binary")

	// From A, flush says what to do, and stop pauses B's session
	use(dirA)
	require.ErrorContains(t, app.MutagenSyncFlush(), "ddev restart")
	requireSessions(t, dataA)
	require.NoError(t, app.Stop(false, false))
	requireSessions(t, dataB, name+" paused")
	require.NoError(t, app.Start())
	requireSynced(t, app, "from-container")
	requireSessions(t, dataA, name)
	requireSessions(t, dataB)

	// Reset from B ends A's session
	use(dirB)
	require.NoError(t, ddevapp.MutagenReset(app))
	requireSessions(t, dataA)
	requireSessions(t, dataB)
	require.False(t, dockerutil.VolumeExists(ddevapp.GetMutagenVolumeName(app)))

	// A's session is still active when its web container was removed by hand
	use(dirA)
	require.NoError(t, app.Start())
	web, err := ddevapp.GetContainer(app, "web")
	require.NoError(t, err)
	require.NoError(t, dockerutil.RemoveContainer(web.ID))
	requireSessions(t, dataA, name)
	use(dirB)
	require.NoError(t, app.Start())
	requireSessions(t, dataA)
	requireSessions(t, dataB, name)
	requireSynced(t, app, "from-container")

	// Delete from A ends B's session
	use(dirA)
	require.NoError(t, app.Stop(true, false))
	requireSessions(t, dataB)
}

// TestMutagenDeepGlobalDir tests that Mutagen reaches its daemon from a global directory too deep for a Unix socket
func TestMutagenDeepGlobalDir(t *testing.T) {
	require.NoError(t, ddevapp.DownloadMutagenIfNeeded())
	binDir := globalconfig.GetDDEVBinDir()
	tmpDir := testcommon.CreateTmpDir("Deep_")
	t.Setenv("MUTAGEN_DATA_DIRECTORY", os.Getenv("MUTAGEN_DATA_DIRECTORY"))
	t.Setenv("DDEV_XDG_CONFIG_HOME", filepath.Join(tmpDir, strings.Repeat("d", 100)))
	require.NoError(t, fileutil.CopyDir(binDir, globalconfig.GetDDEVBinDir()))
	dataDir := globalconfig.GetMutagenDataDirectory()
	t.Cleanup(func() {
		ddevapp.StopMutagenDaemon(dataDir)
		_ = os.RemoveAll(tmpDir)
		_ = os.RemoveAll(dataDir)
	})
	// Autostart waits for the daemon, a separate 'daemon start' doesn't
	out, err := exec.RunHostCommand(globalconfig.GetMutagenPath(), "sync", "list")
	require.NoError(t, err, "no daemon for %s: %s", dataDir, out)
}
