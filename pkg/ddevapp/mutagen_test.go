package ddevapp_test

import (
	"fmt"
	"os"
	"path"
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
	"github.com/ddev/ddev/pkg/versionconstants"
	"github.com/stretchr/testify/require"
)

// writeMutagenDaemonRecord replaces the record in the project's Mutagen volume, or removes it when record is empty.
func writeMutagenDaemonRecord(t *testing.T, app *ddevapp.DdevApp, record string) {
	t.Helper()
	cmd := `if [ -z "$RECORD" ]; then rm -f /mnt/mutagen/.ddev-mutagen-daemon; else printf %s "$RECORD" >/mnt/mutagen/.ddev-mutagen-daemon; fi`
	_, out, err := dockerutil.RunSimpleContainer(versionconstants.UtilitiesImage, "write-mutagen-daemon-"+util.RandString(6), []string{"sh", "-c", cmd}, nil, []string{"RECORD=" + record}, []string{ddevapp.GetMutagenVolumeName(app) + ":/mnt/mutagen"}, "", true, false, nil, nil, nil)
	require.NoError(t, err, out)
}

// requireMutagenStatus fails the test unless the project's Mutagen sync has the wanted status.
func requireMutagenStatus(t *testing.T, app *ddevapp.DdevApp, want string) {
	t.Helper()
	status, short, long, err := app.MutagenStatus()
	require.NoError(t, err, "could not run Mutagen sync list: status=%s short=%s long=%v", status, short, long)
	require.Equal(t, want, status, "wrong Mutagen status: status=%s short=%s long=%v", status, short, long)
}

// requireNoMutagenProcess fails the test if a mutagen process is still running.
// Zombies don't count: a daemon that has exited can stay unreaped for many
// seconds when PID 1 is busy, as systemd is on WSL2 with Docker Desktop.
func requireNoMutagenProcess(t *testing.T) {
	t.Helper()
	out, err := exec.RunHostCommand("ps", "-e", "-o", "stat=,comm=")
	require.NoError(t, err, "ps failed: %s", out)
	var running []string
	for line := range strings.Lines(out) {
		stat, comm, ok := strings.Cut(strings.TrimSpace(line), " ")
		if ok && !strings.HasPrefix(stat, "Z") && filepath.Base(strings.TrimSpace(comm)) == "mutagen" {
			running = append(running, strings.TrimSpace(line))
		}
	}
	require.Empty(t, running, "Mutagen process still running")
}

// logMutagenDiagnostics logs Mutagen's own view of the world, for use when a test has failed.
func logMutagenDiagnostics(t *testing.T) {
	t.Helper()
	for _, c := range [][]string{
		{globalconfig.GetMutagenPath(), "sync", "list", "-l"},
		{DdevBin, "utility", "mutagen-diagnose", "--all"},
		{"bash", "-c", "ps -ef | grep [m]utagen"},
	} {
		out, err := exec.RunHostCommand(c[0], c[1:]...)
		t.Logf("MUTAGEN DIAGNOSTIC %v (MUTAGEN_DATA_DIRECTORY=%s) err=%v:\n%s", c, globalconfig.GetMutagenDataDirectory(), err, out)
	}
}

// TestMutagenSimple tests basic Mutagen functionality
func TestMutagenSimple(t *testing.T) {
	if nodeps.IsWindows() {
		t.Skip("TestMutagenSimple takes way too long on Windows, skipping")
	}
	if nodeps.IsWSL2MirroredMode() {
		t.Skip("Skipping TestMutagenSimple in WSL2 mirrored mode; It can fail randomly on the 'composer install' step due to network issues, unable to download random dependencies from either dist or source.")
	}
	testcommon.SkipUnlessDefaultEnvironment(t)

	// Make sure there's not an existing Mutagen running, perhaps in wrong directory
	_, _ = exec.RunHostCommand("pkill", "mutagen")

	// Make sure this leaves us in the original test directory
	origDir, _ := os.Getwd()

	// CodeIgniter has a small Composer tree, so network trouble is unlikely to fail the install
	site := FullTestSites[slices.IndexFunc(FullTestSites, func(s testcommon.TestSite) bool { return s.Name == "TestPkgCodeigniter4" })]
	// We will create directory from scratch, as we'll be removing files and changing it.
	app := &ddevapp.DdevApp{Name: site.Name}
	_ = app.Stop(true, false)
	_ = globalconfig.RemoveProjectInfo(site.Name)

	err := site.Prepare()
	require.NoError(t, err)
	runTime := util.TimeTrackC(fmt.Sprintf("%s %s", site.Name, t.Name()))

	err = app.Init(site.Dir)
	require.NoError(t, err)
	app.SetPerformanceMode(types.PerformanceModeMutagen)
	err = app.WriteConfig()
	require.NoError(t, err)

	t.Cleanup(func() {
		runTime()
		err = os.Chdir(origDir)
		require.NoError(t, err)
		err = app.Stop(true, false)
		require.NoError(t, err)
		require.False(t, dockerutil.VolumeExists(ddevapp.GetMutagenVolumeName(app)))
	})
	// Registered after the Stop cleanup, so it runs first while the project still exists
	t.Cleanup(func() {
		if t.Failed() {
			logMutagenDiagnostics(t)
		}
	})

	start := time.Now()
	step := func(name string) {
		t.Helper()
		t.Logf("STEP (+%s): %s", time.Since(start).Round(time.Second), name)
	}

	step("first Start()")
	err = app.Start()
	require.NoError(t, err, "first Start()")

	require.True(t, dockerutil.VolumeExists(ddevapp.GetMutagenVolumeName(app)))

	// Make sure that we've added the proper config into the mutagen.yml file
	// These should *not* be added if NoBindMounts is true
	if !globalconfig.DdevGlobalConfig.NoBindMounts {
		mutagenFile := ddevapp.GetMutagenConfigFilePath(app)
		for _, d := range app.GetUploadDirs() {
			searchDir := path.Join(app.Docroot, d)
			exists, err := fileutil.FgrepStringInFile(mutagenFile, `- "/`+searchDir+`"`)
			require.NoError(t, err)
			require.True(t, exists, `upload_dir "/%s" not found in Mutagen config`, d)
		}
	}

	desc, err := app.Describe(false)
	require.True(t, desc["mutagen_enabled"].(bool))

	// Make sure the sync is there
	step("check sync is ok")
	requireMutagenStatus(t, app, "ok")

	// Remove the vendor directory and sync
	step("remove vendor and flush")
	err = os.RemoveAll(filepath.Join(app.AppRoot, "vendor"))
	require.NoError(t, err)
	err = app.MutagenSyncFlush()
	require.NoError(t, err)
	_, _, err = app.Exec(&ddevapp.ExecOpts{
		Cmd: "test -d /var/www/html/vendor",
	})
	require.Error(t, err, "/var/www/html/vendor exists and it should not")

	_, _, err = app.Composer([]string{"config", "--no-plugins", "allow-plugins", "true"})
	require.NoError(t, err)

	// Now composer install again and make sure all the stuff comes back
	step("composer install")
	stdout, stderr, err := app.Composer([]string{"install", "--no-progress", "--no-interaction"})
	require.NoError(t, err, "stdout=%s, stderr=%s, err=%v", stdout, stderr, err)
	_, _, err = app.Exec(&ddevapp.ExecOpts{
		Cmd: "test -f vendor/bin/phpunit >/dev/null",
	})
	require.NoError(t, err)

	err = app.MutagenSyncFlush()
	require.NoError(t, err)
	require.FileExists(t, filepath.Join(app.AppRoot, "vendor/bin/phpunit"))

	// Stop app, should result in paused sync
	step("Stop() should pause sync")
	err = app.Stop(false, false)
	require.NoError(t, err, "Stop() before daemon stop")
	requireMutagenStatus(t, app, "paused")

	// Make sure we can stop the daemon
	step("StopMutagenDaemon")
	ddevapp.StopMutagenDaemon("")
	if nodeps.IsMacOS() || nodeps.IsLinux() {
		// Verify that the Mutagen daemon stopped/died
		sleepWait := time.Second * 1
		if nodeps.IsLinux() {
			sleepWait = time.Second * 5
		}
		time.Sleep(sleepWait)
		requireNoMutagenProcess(t)
	}

	out, err := exec.RunHostCommand(globalconfig.GetMutagenPath(), "sync", "list")
	require.NoError(t, err, "Mutagen sync list failed with MUTAGEN_DATA_DIRECTORY=%s: out=%s: %v", globalconfig.GetMutagenDataDirectory(), out, err)
	require.Contains(t, out, "Started Mutagen daemon in background")

	step("second Start() after daemon stop")
	err = app.Start()
	require.NoError(t, err, "second Start() after StopMutagenDaemon")

	// Make sure sync is down on pause also
	step("Pause() should pause sync")
	err = app.Pause()
	require.NoError(t, err, "Pause()")
	requireMutagenStatus(t, app, "paused")

	// And that it's re-established when we start again
	step("third Start() after Pause()")
	err = app.Start()
	require.NoError(t, err, "third Start() after Pause()")
	requireMutagenStatus(t, app, "ok")

	err = app.Stop(false, false)
	require.NoError(t, err, "Stop() before mutagen-agents.tar.gz removal")

	// Remove the mutagen-agents.tar.gz file if it exists and start the app
	if fileutil.FileExists(filepath.Join(globalconfig.GetDDEVBinDir(), "mutagen-agents.tar.gz")) {
		err = os.Remove(filepath.Join(globalconfig.GetDDEVBinDir(), "mutagen-agents.tar.gz"))
		require.NoError(t, err)
	}
	step("Start() without mutagen-agents.tar.gz")
	err = app.Start()
	require.NoError(t, err, "Start() without mutagen-agents.tar.gz")
	// Verify that the mutagen-agents.tar.gz file was downloaded
	require.FileExists(t, filepath.Join(globalconfig.GetDDEVBinDir(), "mutagen-agents.tar.gz"))
	// Remove the mutagen-agents.tar.gz file again and restart the app
	err = os.Remove(filepath.Join(globalconfig.GetDDEVBinDir(), "mutagen-agents.tar.gz"))
	require.NoError(t, err)
	step("Restart() without mutagen-agents.tar.gz")
	err = app.Restart()
	require.NoError(t, err, "Restart() without mutagen-agents.tar.gz")
	// Verify again that the mutagen-agents.tar.gz file was downloaded
	require.FileExists(t, filepath.Join(globalconfig.GetDDEVBinDir(), "mutagen-agents.tar.gz"))

	// Make sure Mutagen daemon gets stopped on poweroff
	step("PowerOff")
	ddevapp.PowerOff()
	if nodeps.IsMacOS() || nodeps.IsLinux() {
		// Verify that the Mutagen daemon stopped/died
		sleepWait := time.Second * 5
		time.Sleep(sleepWait)
		requireNoMutagenProcess(t)
	}
}

// TestMutagenConfigChange tests Mutagen new session creation on mutagen.yml change
func TestMutagenConfigChange(t *testing.T) {
	if !nodeps.IsMacOS() {
		t.Skip("TestMutagenConfigChange runs only on macOS (without Colima), skipping")
	}

	// Make sure there's not an existing Mutagen running, perhaps in wrong directory
	_, _ = exec.RunHostCommand("pkill", "mutagen")

	// Make sure this leaves us in the original test directory
	origDir, _ := os.Getwd()

	// Use Drupal11 as it is a good target for Composer failures
	site := FullTestSites[16]
	// We will create directory from scratch, as we'll be removing files and changing it.
	app := &ddevapp.DdevApp{Name: site.Name}
	_ = app.Stop(true, false)
	_ = globalconfig.RemoveProjectInfo(site.Name)

	err := site.Prepare()
	require.NoError(t, err)
	runTime := util.TimeTrackC(fmt.Sprintf("%s %s", site.Name, t.Name()))

	err = app.Init(site.Dir)
	require.NoError(t, err)
	app.SetPerformanceMode(types.PerformanceModeMutagen)
	err = app.WriteConfig()
	require.NoError(t, err)

	t.Cleanup(func() {
		runTime()
		err = os.Chdir(origDir)
		require.NoError(t, err)
		err = app.Stop(true, false)
		require.NoError(t, err)
		// We can remove mutagen.yml and it will be recreated.
		_ = os.RemoveAll(app.GetConfigPath("mutagen/mutagen.yml"))
		require.False(t, dockerutil.VolumeExists(ddevapp.GetMutagenVolumeName(app)))
	})
	err = app.Start()
	require.NoError(t, err)

	origSyncID, err := app.GetMutagenSyncID()
	require.NoError(t, err)

	// On first start, we have the standard hash from the ddev-provided mutagen.yml
	firstStartHash, err := ddevapp.GetMutagenConfigFileHashLabel(app)
	require.NoError(t, err)

	err = app.Restart()
	require.NoError(t, err)

	// After a restart, nothing should have changed, so we should have same label
	secondStartHash, err := ddevapp.GetMutagenConfigFileHashLabel(app)
	require.NoError(t, err)

	afterRestartSyncID, err := app.GetMutagenSyncID()
	require.NoError(t, err)
	require.Equal(t, origSyncID, afterRestartSyncID)

	require.Equal(t, firstStartHash, secondStartHash)

	err = app.Stop(false, false)
	require.NoError(t, err)

	// Now change the mutagen.yml
	err = fileutil.CopyFile(filepath.Join(origDir, "testdata", t.Name(), "mutagen.yml"), app.GetConfigPath(filepath.Join("mutagen", "mutagen.yml")))
	require.NoError(t, err)

	err = app.Start()
	require.NoError(t, err)

	thirdStartHash, err := ddevapp.GetMutagenConfigFileHashLabel(app)
	require.NoError(t, err)

	afterChangeSyncID, err := app.GetMutagenSyncID()
	require.NoError(t, err)
	require.NotEqual(t, origSyncID, afterChangeSyncID)

	require.NotEqual(t, firstStartHash, thirdStartHash)

	util.Debug("origSyncID=%s afterRestartSyncID=%s afterChangeSyncID=%s", origSyncID, afterRestartSyncID, afterChangeSyncID)
}

// TestMutagenSwitchToNone checks that no Mutagen sync session survives a switch
// from performance_mode mutagen to none, see https://github.com/ddev/ddev/issues/9223
func TestMutagenSwitchToNone(t *testing.T) {
	if nodeps.IsWindows() {
		t.Skip("TestMutagenSwitchToNone takes way too long on Windows, skipping")
	}
	testcommon.SkipUnlessDefaultEnvironment(t)
	if globalconfig.DdevGlobalConfig.NoBindMounts {
		t.Skip("Mutagen can't be disabled with no_bind_mounts, skipping")
	}

	// Make sure there's not an existing Mutagen running, perhaps in wrong directory
	_, _ = exec.RunHostCommand("pkill", "mutagen")

	// Make sure this leaves us in the original test directory
	origDir, _ := os.Getwd()

	site := FullTestSites[slices.IndexFunc(FullTestSites, func(s testcommon.TestSite) bool { return s.Name == "TestPkgCodeigniter4" })]
	app := &ddevapp.DdevApp{Name: site.Name}
	_ = app.Stop(true, false)
	_ = globalconfig.RemoveProjectInfo(site.Name)

	err := site.Prepare()
	require.NoError(t, err)
	runTime := util.TimeTrackC(fmt.Sprintf("%s %s", site.Name, t.Name()))

	err = app.Init(site.Dir)
	require.NoError(t, err)

	t.Cleanup(func() {
		runTime()
		err = os.Chdir(origDir)
		require.NoError(t, err)
		err = app.Stop(true, false)
		require.NoError(t, err)
		require.False(t, ddevapp.MutagenSyncExists(app))
		require.False(t, dockerutil.VolumeExists(ddevapp.GetMutagenVolumeName(app)))
	})
	t.Cleanup(func() {
		if t.Failed() {
			logMutagenDiagnostics(t)
		}
	})

	startWithMutagenAndWriteThenSwitchToNone := func() {
		app.SetPerformanceMode(types.PerformanceModeMutagen)
		require.NoError(t, app.WriteConfig())
		require.NoError(t, app.Start())
		require.True(t, ddevapp.MutagenSyncExists(app), "Mutagen sync session missing after Start() with performance_mode mutagen")

		// The large file keeps Mutagen busy long enough that only a flush gets the
		// small one to the host before the session ends
		_, _, err = app.Exec(&ddevapp.ExecOpts{Cmd: "head -c 100000000 /dev/urandom > switch-to-none.bin && echo written-in-container > switch-to-none.txt"})
		require.NoError(t, err)

		app.SetPerformanceMode(types.PerformanceModeNone)
		require.NoError(t, app.WriteConfig())
	}
	requireWriteOnHost := func() {
		content, err := os.ReadFile(filepath.Join(app.AppRoot, "switch-to-none.txt"))
		require.NoError(t, err, "a write in the web container didn't reach the host before the session ended")
		require.Equal(t, "written-in-container\n", string(content))
		require.NoError(t, os.Remove(filepath.Join(app.AppRoot, "switch-to-none.txt")))
		require.NoError(t, os.Remove(filepath.Join(app.AppRoot, "switch-to-none.bin")))
	}

	startWithMutagenAndWriteThenSwitchToNone()
	require.NoError(t, app.Restart())
	require.False(t, ddevapp.MutagenSyncExists(app), "Mutagen sync session still exists after switching to performance_mode none and restarting")
	requireWriteOnHost()

	require.NoError(t, app.Stop(false, false))
	startWithMutagenAndWriteThenSwitchToNone()
	require.NoError(t, ddevapp.MutagenReset(app))
	require.False(t, ddevapp.MutagenSyncExists(app), "Mutagen sync session still exists after switching to performance_mode none and MutagenReset()")
	require.False(t, dockerutil.VolumeExists(ddevapp.GetMutagenVolumeName(app)), "Mutagen volume still exists after switching to performance_mode none and MutagenReset()")
	requireWriteOnHost()
}

// TestMutagenDiagnose tests the MutagenDiagnose function
func TestMutagenDiagnose(t *testing.T) {
	if nodeps.IsWindows() {
		t.Skip("TestMutagenDiagnose skipped on Windows")
	}

	// Make sure there's not an existing Mutagen running
	_, _ = exec.RunHostCommand("pkill", "mutagen")

	// Use a simple test site
	site := TestSites[0]
	app := &ddevapp.DdevApp{Name: site.Name}
	_ = app.Stop(true, false)
	_ = globalconfig.RemoveProjectInfo(site.Name)

	err := site.Prepare()
	require.NoError(t, err)

	err = app.Init(site.Dir)
	require.NoError(t, err)
	app.SetPerformanceMode(types.PerformanceModeMutagen)
	err = app.WriteConfig()
	require.NoError(t, err)

	t.Cleanup(func() {
		err = app.Stop(true, false)
		require.NoError(t, err)
	})

	err = app.Start()
	require.NoError(t, err)

	// Run DiagnoseMutagenConfiguration
	result := ddevapp.DiagnoseMutagenConfiguration(app)
	require.NotNil(t, result)

	// Basic sanity checks on the diagnostic result
	require.True(t, result.SessionExists, "Mutagen session should exist")
	require.NotEmpty(t, result.SyncStatus, "Sync status should not be empty")
	require.GreaterOrEqual(t, result.VolumeSize, int64(0), "Volume size should be >= 0")
	require.NotEmpty(t, result.VolumeSizeHuman, "Volume size human should not be empty")

	// Check that volume was detected
	volumeName := ddevapp.GetMutagenVolumeName(app)
	require.True(t, dockerutil.VolumeExists(volumeName), "Mutagen volume should exist")

	// Verify issue counting logic:
	// When HasProblems is true, IssueCount should include those problems
	// When HasProblems is false, Problems slice should be empty
	if result.HasProblems {
		// If HasProblems is set, IssueCount should reflect at least 1 issue from sync problems
		require.GreaterOrEqual(t, result.IssueCount, 1, "IssueCount should be >= 1 when HasProblems is true")
	} else {
		// When there are no sync problems, Problems slice should be empty
		require.Empty(t, result.Problems, "Problems slice should be empty when HasProblems is false")
	}

	// For a healthy sync (status "ok"), HasProblems should be false
	if result.SyncStatus == "ok" {
		require.False(t, result.HasProblems, "HasProblems should be false when sync status is 'ok'")
	}
}

// TestMutagenHandoff checks that a sync session held by another Mutagen daemon,
// as after an upgrade gives a DDEV_XDG_CONFIG_HOME its own daemon, moves to this
// global directory's daemon without a new volume, and with the other session's history.
func TestMutagenHandoff(t *testing.T) {
	if nodeps.IsWindows() {
		t.Skip("TestMutagenHandoff skipped on Windows")
	}

	tmpXdgConfigHomeDir := testcommon.CopyGlobalDdevDir(t)
	t.Cleanup(func() { testcommon.ResetGlobalDdevDir(t, tmpXdgConfigHomeDir) })
	require.NoError(t, ddevapp.DownloadMutagenIfNeeded())

	projectDir := testcommon.CreateTmpDir(t.Name())
	require.NoError(t, os.WriteFile(filepath.Join(projectDir, "index.php"), []byte("<?php\n"), 0644))
	app, err := ddevapp.NewApp(projectDir, false)
	require.NoError(t, err)
	app.Name = "mutagen-handoff-" + util.RandString(5)
	app.Type = nodeps.AppTypePHP
	app.SetPerformanceMode(types.PerformanceModeMutagen)
	require.NoError(t, app.WriteConfig())

	firstMutagen := globalconfig.GetMutagenPath()
	firstDataDir := globalconfig.GetMutagenDataDirectory()
	secondXdgConfigHome := testcommon.CreateTmpDir(t.Name() + "_xdg")
	secondDataDir := globalconfig.MutagenDataDirectoryFor(filepath.Join(secondXdgConfigHome, "ddev"))
	// Keep the upgrade prompt from powering off projects outside the test.
	globalconfig.DdevGlobalConfig.LastStartedVersion = globalconfig.New().LastStartedVersion
	firstGlobalConfig := globalconfig.DdevGlobalConfig
	require.NoError(t, globalconfig.WriteGlobalConfig(firstGlobalConfig))
	useGlobalDir := func(dir string) {
		t.Helper()
		t.Setenv("DDEV_XDG_CONFIG_HOME", dir)
		globalconfig.EnsureGlobalConfig()
		_ = globalconfig.GetMutagenDataDirectory()
	}
	mutagenIn := func(dataDir string, args ...string) (string, error) {
		cmd := exec.HostCommand(firstMutagen, args...)
		cmd.Env = append(cmd.Env, "MUTAGEN_DATA_DIRECTORY="+dataDir)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	t.Cleanup(func() {
		defer os.RemoveAll(projectDir)
		defer os.RemoveAll(secondXdgConfigHome)
		defer os.RemoveAll(secondDataDir)
		defer func() { _, _ = mutagenIn(secondDataDir, "daemon", "stop") }()
		globalconfig.EnsureGlobalConfig()
		require.NoError(t, app.Stop(true, false))
	})

	// Checking the home daemon for a session must not leave it running from this global directory's binary;
	// an idle one may be stopped
	homeDaemonRunning := func() bool {
		cmd := exec.HostCommand(globalconfig.GetMutagenPath(), "sync", "list")
		cmd.Env = append(cmd.Env, "MUTAGEN_DATA_DIRECTORY="+globalconfig.GetLegacyMutagenDataDirectory(), "MUTAGEN_DISABLE_AUTOSTART=1")
		return cmd.Run() == nil
	}
	homeWasRunning := homeDaemonRunning()
	require.NoError(t, app.Start())
	if !homeWasRunning {
		require.False(t, homeDaemonRunning())
	}
	syncName := ddevapp.MutagenSyncName(app.Name)
	volumeLabel, err := ddevapp.GetMutagenVolumeLabel(app)
	require.NoError(t, err)

	useGlobalDir(secondXdgConfigHome)
	require.NoError(t, globalconfig.WriteGlobalConfig(firstGlobalConfig))
	globalconfig.EnsureGlobalConfig()
	require.NoFileExists(t, globalconfig.GetMutagenPath())
	require.NoError(t, app.Start())
	out, err := mutagenIn(firstDataDir, "sync", "list", syncName)
	require.Error(t, err, out)
	require.Contains(t, out, "did not match any sessions")
	requireMutagenStatus(t, app, "ok")
	handoffVolumeLabel, err := ddevapp.GetMutagenVolumeLabel(app)
	require.NoError(t, err)
	require.Equal(t, volumeLabel, handoffVolumeLabel)

	// Flush and stop from the first directory while the second daemon holds the session.
	useGlobalDir(tmpXdgConfigHomeDir)
	require.NoError(t, os.WriteFile(filepath.Join(app.AppRoot, "deleted.txt"), []byte("deleted"), 0644))
	require.NoError(t, app.MutagenSyncFlush())
	_, _, err = app.Exec(&ddevapp.ExecOpts{Cmd: "test -f deleted.txt"})
	require.NoError(t, err)
	require.NoError(t, app.Stop(false, false))
	out, err = mutagenIn(secondDataDir, "sync", "list", "--template", "{{ json (index . 0) }}", syncName)
	require.NoError(t, err, out)
	require.Contains(t, out, `"paused":true`)

	// Only the paused session's history can distinguish a host deletion from a new container file.
	require.NoError(t, os.Remove(filepath.Join(app.AppRoot, "deleted.txt")))
	require.NoError(t, os.WriteFile(filepath.Join(app.AppRoot, "added.txt"), []byte("added"), 0644))
	require.NoError(t, app.Start())

	newVolumeLabel, err := ddevapp.GetMutagenVolumeLabel(app)
	require.NoError(t, err)
	require.Equal(t, volumeLabel, newVolumeLabel, "the Mutagen volume was recreated")
	out, err = mutagenIn(secondDataDir, "sync", "list", syncName)
	require.Error(t, err, out)
	require.Contains(t, out, "did not match any sessions")
	requireMutagenStatus(t, app, "ok")
	require.NoFileExists(t, filepath.Join(app.AppRoot, "deleted.txt"))
	_, _, err = app.Exec(&ddevapp.ExecOpts{Cmd: "test ! -e deleted.txt && test -f added.txt"})
	require.NoError(t, err)

	// Both commands must find the session through the second configuration, even when it is already paused.
	for _, args := range [][]string{{"stop", "--unlist"}, {"delete", "-Oy"}} {
		useGlobalDir(tmpXdgConfigHomeDir)
		require.NoError(t, app.Start())
		require.NoError(t, ddevapp.PauseMutagenSync(app))
		useGlobalDir(secondXdgConfigHome)
		cmd := exec.HostCommand(DdevBin, args...)
		cmd.Dir = app.AppRoot
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", output)
		require.NotContains(t, string(output), "Unable to flush Mutagen sync session")
		out, err = mutagenIn(firstDataDir, "sync", "list", syncName)
		require.Error(t, err, out)
		require.Contains(t, out, "did not match any sessions")
	}

	// A damaged record, or one that names a data directory other than its global directory's,
	// is ignored, so the project is still deleted, and its session is left behind.
	bogusDataDir := filepath.Join(tmpXdgConfigHomeDir, "bogus")
	require.NoError(t, os.Mkdir(bogusDataDir, 0700))
	for _, record := range []string{"not json", fmt.Sprintf(`{"data_directory":%q,"global_directory":%q}`, bogusDataDir, filepath.Join(tmpXdgConfigHomeDir, "ddev"))} {
		useGlobalDir(tmpXdgConfigHomeDir)
		require.NoError(t, app.Start())
		require.NoError(t, app.Stop(false, false))
		writeMutagenDaemonRecord(t, app, record)
		useGlobalDir(secondXdgConfigHome)
		cmd := exec.HostCommand(DdevBin, "delete", "-Oy")
		cmd.Dir = app.AppRoot
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", output)
		require.NoDirExists(t, filepath.Join(bogusDataDir, "daemon"))
		out, err = mutagenIn(firstDataDir, "sync", "terminate", syncName)
		require.NoError(t, err, out)
	}
}

// TestMutagenLegacyHandoff checks that a sync session in ~/.ddev_mutagen_data_directory,
// where every global directory kept its sessions before it had its own daemon, moves to
// this global directory's daemon without a new volume, and with the session's history.
func TestMutagenLegacyHandoff(t *testing.T) {
	if nodeps.IsWindows() {
		t.Skip("TestMutagenLegacyHandoff skipped on Windows")
	}

	tmpXdgConfigHomeDir := testcommon.CopyGlobalDdevDir(t)
	t.Cleanup(func() { testcommon.ResetGlobalDdevDir(t, tmpXdgConfigHomeDir) })
	require.NoError(t, ddevapp.DownloadMutagenIfNeeded())
	currentDataDir := globalconfig.GetMutagenDataDirectory()
	// A sibling keeps the daemon socket path short and allows a rename.
	legacyDataDir := filepath.Join(filepath.Dir(currentDataDir), "legacy_mtg")
	globalconfig.SetLegacyMutagenDataDirectoryForTest(legacyDataDir)
	t.Cleanup(func() { globalconfig.SetLegacyMutagenDataDirectoryForTest("") })
	mutagenIn := func(dataDir string, args ...string) (string, error) {
		cmd := exec.HostCommand(globalconfig.GetMutagenPath(), args...)
		cmd.Env = append(cmd.Env, "MUTAGEN_DATA_DIRECTORY="+dataDir)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	projectDir := testcommon.CreateTmpDir(t.Name())
	require.NoError(t, os.WriteFile(filepath.Join(projectDir, "index.php"), []byte("<?php\n"), 0644))
	app, err := ddevapp.NewApp(projectDir, false)
	require.NoError(t, err)
	app.Name = "mutagen-legacy-" + util.RandString(5)
	app.Type = nodeps.AppTypePHP
	app.SetPerformanceMode(types.PerformanceModeMutagen)
	require.NoError(t, app.WriteConfig())
	t.Cleanup(func() {
		defer os.RemoveAll(projectDir)
		defer os.RemoveAll(legacyDataDir)
		defer func() { _, _ = mutagenIn(legacyDataDir, "daemon", "stop") }()
		require.NoError(t, app.Stop(true, false))
	})

	require.NoError(t, app.Start())
	syncName := ddevapp.MutagenSyncName(app.Name)
	volumeLabel, err := ddevapp.GetMutagenVolumeLabel(app)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(app.AppRoot, "deleted.txt"), []byte("deleted"), 0644))
	require.NoError(t, app.MutagenSyncFlush())
	_, _, err = app.Exec(&ddevapp.ExecOpts{Cmd: "test -f deleted.txt"})
	require.NoError(t, err)
	require.NoError(t, app.Stop(false, false))

	// Make it look like an earlier DDEV started the project: its session in the legacy daemon, and no record.
	ddevapp.StopMutagenDaemon("")
	require.NoError(t, os.Rename(currentDataDir, legacyDataDir))
	writeMutagenDaemonRecord(t, app, "")

	require.NoError(t, os.Remove(filepath.Join(app.AppRoot, "deleted.txt")))
	require.NoError(t, os.WriteFile(filepath.Join(app.AppRoot, "added.txt"), []byte("added"), 0644))
	require.NoError(t, app.Start())

	// The legacy daemon, which the handoff started, is stopped again.
	cmd := exec.HostCommand(globalconfig.GetMutagenPath(), "sync", "list")
	cmd.Env = append(cmd.Env, "MUTAGEN_DATA_DIRECTORY="+legacyDataDir, "MUTAGEN_DISABLE_AUTOSTART=1")
	require.Error(t, cmd.Run())

	newVolumeLabel, err := ddevapp.GetMutagenVolumeLabel(app)
	require.NoError(t, err)
	require.Equal(t, volumeLabel, newVolumeLabel, "the Mutagen volume was recreated")
	out, err := mutagenIn(legacyDataDir, "sync", "list", syncName)
	require.Error(t, err, out)
	require.Contains(t, out, "did not match any sessions")
	requireMutagenStatus(t, app, "ok")
	_, _, err = app.Exec(&ddevapp.ExecOpts{Cmd: "test ! -e deleted.txt && test -f added.txt"})
	require.NoError(t, err)

	// When an earlier DDEV starts the project again in the legacy daemon, both daemons hold a session,
	// and the next start ends the legacy one.
	require.NoError(t, app.Stop(false, false))
	ddevapp.StopMutagenDaemon("")
	require.NoError(t, os.RemoveAll(legacyDataDir))
	require.NoError(t, fileutil.CopyDir(currentDataDir, legacyDataDir))
	out, err = mutagenIn(legacyDataDir, "sync", "list", syncName)
	require.NoError(t, err, out)
	require.NoError(t, app.Start())
	out, err = mutagenIn(legacyDataDir, "sync", "list", syncName)
	require.Error(t, err, out)
	require.Contains(t, out, "did not match any sessions")
	requireMutagenStatus(t, app, "ok")
}
