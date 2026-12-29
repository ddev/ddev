package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ddev/ddev/pkg/config/types"
	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/output"
	"github.com/ddev/ddev/pkg/testcommon"
	"github.com/ddev/ddev/pkg/testsetup"
	"github.com/ddev/ddev/pkg/util"
	"github.com/ddev/ddev/pkg/versionconstants"
	asrt "github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func init() {
	globalconfig.EnsureGlobalConfig()
	// Tests in this package run in-process against command vars like
	// UtilityCmd directly (see TestTLSDiagnoseCommandRegistered), so the
	// command tree needs to exist here too, not just in the real binary's
	// cmd.Execute().
	RegisterCommands()
}

var (
	// DdevBin is the full path to the DDEV binary
	DdevBin   = "ddev"
	TestSites = []testcommon.TestSite{
		{
			SourceURL:                     "https://wordpress.org/wordpress-5.8.2.tar.gz",
			ArchiveInternalExtractionPath: "wordpress/",
			FilesTarballURL:               "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/wordpress5.8.2_files.tar.gz",
			DBTarURL:                      "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/wordpress5.8.2_db.sql.tar.gz",
			Docroot:                       "",
			Type:                          nodeps.AppTypeWordPress,
			WebserverType:                 nodeps.WebserverNginxFPM,
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/readme.html", Expect: "Welcome. WordPress is a very special project to me."},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/", Expect: "this post has a photo"},
			FilesImageURI:                 "/wp-content/uploads/2021/12/DSCF0436-randy-and-nancy-with-traditional-wedding-out-fit-2048x1536.jpg",
			Name:                          "TestCmdWordpress",
			HTTPProbeURI:                  "wp-admin/setup-config.php",
		},
		// Drupal6 is used here because it is smaller and we do not actually
		// care much about CMS functionality.
		{
			Name:                          "TestCmdDrupal6",
			SourceURL:                     "https://ftp.drupal.org/files/projects/drupal-6.38.tar.gz",
			ArchiveInternalExtractionPath: "drupal-6.38/",
			DBTarURL:                      "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/drupal6.38_db.tar.gz",
			FullSiteTarballURL:            "",
			FilesTarballURL:               "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/drupal6_files.tar.gz",
			Docroot:                       "",
			Type:                          nodeps.AppTypeDrupal6,
			WebserverType:                 nodeps.WebserverNginxFPM,
			Safe200URIWithExpectation:     testcommon.URIWithExpect{URI: "/CHANGELOG.txt", Expect: "Drupal 6.38, 2016-02-24"},
			DynamicURI:                    testcommon.URIWithExpect{URI: "/node/2", Expect: "This is a story. The story is somewhat shaky"},
			FilesImageURI:                 "/sites/default/files/garland_logo.jpg",
		},
	}
)

func TestMain(m *testing.M) {
	testcommon.ClearDockerEnv()
	DdevBin = testsetup.MustResolveDdevBinary()

	var ver string
	if out, err := osexec.Command(DdevBin, "--version", "-j").Output(); err == nil {
		for line := range strings.SplitSeq(string(out), "\n") {
			var msg struct {
				Raw struct {
					Version string `json:"version"`
				} `json:"raw"`
			}
			if json.Unmarshal([]byte(line), &msg) == nil && msg.Raw.Version != "" {
				ver = msg.Raw.Version
				break
			}
		}
	}
	output.UserOut.Printf("Running DDEV with ddev=%s (%s)\n", DdevBin, ver)

	err := os.Setenv("DDEV_NONINTERACTIVE", "true")
	if err != nil {
		output.UserErr.Errorln("could not set noninteractive mode, failed to Setenv, err: ", err)
	}

	// We don't want the tests reporting telemetry.
	_ = os.Setenv("DDEV_NO_INSTRUMENTATION", "true")
	_ = os.Setenv("MUTAGEN_DATA_DIRECTORY", globalconfig.GetMutagenDataDirectory())

	// If GOTEST_SHORT is an integer, then use it as index for a single usage
	// in the array. Any value can be used, it will default to using the
	// first site in the array.
	gotestShort := os.Getenv("GOTEST_SHORT")
	if gotestShort != "" {
		useSite := 0
		if site, err := strconv.Atoi(gotestShort); err == nil && site >= 0 && site < len(TestSites) {
			useSite = site
		}
		TestSites = []testcommon.TestSite{TestSites[useSite]}
	}

	output.UserOut.Debugln("Preparing TestSites")
	for i := range TestSites {
		// Remove any leftover containers/volumes from an interrupted run.
		out, err := osexec.Command(DdevBin, "delete", "-Oy", TestSites[i].Name).CombinedOutput()
		if err != nil {
			output.UserErr.Fatalf("ddev delete -Oy on %s failed: %v, output=%s", TestSites[i].Name, err, out)
		}
		if err = globalconfig.ReadGlobalConfig(); err != nil {
			output.UserErr.Fatalf("Failed to read global config: %v", err)
		}

		output.UserOut.Debugf("Preparing %s", TestSites[i].Name)
		err = TestSites[i].Prepare()
		if err != nil {
			output.UserErr.Fatalf("Prepare() failed in TestMain site=%s, err=%v\n", TestSites[i].Name, err)
		}
	}

	// Keep in-process app.Start() from running a surprise poweroff, and record
	// DdevBin's version so subprocesses like `ddev restart` don't either.
	ddevapp.UpgradeCheck = func() {}
	binVersion := ver
	if binVersion == "" {
		binVersion = versionconstants.DdevVersion
	}
	if globalconfig.DdevGlobalConfig.LastStartedVersion != binVersion {
		err = globalconfig.UpdateGlobalConfig(func(cfg *globalconfig.GlobalConfig) {
			cfg.LastStartedVersion = binVersion
		})
		if err != nil {
			output.UserErr.Fatalf("Failed to update last_started_version: %v", err)
		}
	}

	output.UserOut.Debugln("Running tests.")
	testRun := m.Run()

	removeSites()

	// Avoid being in any of the directories we're cleaning up.
	_ = os.Chdir(os.TempDir())
	for i := range TestSites {
		TestSites[i].Cleanup()
	}

	os.Exit(testRun)
}

func TestGetActiveAppRoot(t *testing.T) {
	assert := asrt.New(t)

	origDir, _ := os.Getwd()

	// Move to a directory that is not inside any project so that
	// GetActiveAppRoot("") has no active project to discover. Earlier tests in
	// this package may have left the working directory inside a project.
	noProjectDir := testcommon.CreateTmpDir(t.Name())
	err := os.Chdir(noProjectDir)
	require.NoError(t, err)
	t.Cleanup(func() {
		err = os.Chdir(origDir)
		assert.NoError(err)
		_ = os.RemoveAll(noProjectDir)
	})

	// Looking for active approot here should fail, because there is none
	_, err = ddevapp.GetActiveAppRoot("")
	require.Error(t, err)
	assert.Contains(err.Error(), "Please specify a project name or change directories")

	// There is also no project named "potato"
	_, err = ddevapp.GetActiveAppRoot("potato")
	assert.Error(err)

	ensureTestSiteRunning(t, TestSites[0])

	// TestSites[0] is running, so we should find it.
	appRoot, err := ddevapp.GetActiveAppRoot(TestSites[0].Name)
	assert.NoError(err)
	assert.Equal(TestSites[0].Dir, appRoot)

	err = os.Chdir(TestSites[0].Dir)
	require.NoError(t, err)

	// We should also now be able to get it in the project directory
	// since it's running and we're in the directory
	appRoot, err = ddevapp.GetActiveAppRoot("")
	assert.NoError(err)
	assert.Equal(TestSites[0].Dir, appRoot)

	// Make sure that shell commands show in regular `ddev` output - launch should show
	b := util.FindBashPath()
	_, err = exec.RunHostCommand(b, "-c", fmt.Sprintf("%s | grep launch", DdevBin))
	assert.NoError(err)

	// And we should be able to stop it and find it as well
	app, err := ddevapp.GetActiveApp("")
	require.NoError(t, err)
	err = app.Stop(false, false)
	require.NoError(t, err)

	appRoot, err = ddevapp.GetActiveAppRoot(app.Name)
	assert.NoError(err)
	assert.Equal(TestSites[0].Dir, appRoot)
}

// TestCreateGlobalDdevDir checks to make sure that DDEV will create a ~/.ddev (and updatecheck)
func TestCreateGlobalDdevDir(t *testing.T) {
	if nodeps.PerformanceModeDefault == types.PerformanceModeMutagen ||
		(globalconfig.DdevGlobalConfig.IsMutagenEnabled() &&
			nodeps.PerformanceModeDefault != types.PerformanceModeNone) ||
		nodeps.NoBindMountsDefault {
		t.Skip("Skipping because this changes homedir and breaks Mutagen functionality")
	}

	assert := asrt.New(t)
	origDir, _ := os.Getwd()

	tmpHomeDir := testcommon.CreateTmpDir("globalDdevCheck")

	t.Cleanup(
		func() {
			_, err := exec.RunHostCommand(DdevBin, "poweroff")
			assert.NoError(err)
			err = os.Chdir(origDir)
			assert.NoError(err)
			err = os.RemoveAll(tmpHomeDir)
			assert.NoError(err)
		})

	err := os.Chdir(TestSites[0].Dir)
	require.NoError(t, err)

	_, dockerHost, _ := dockerutil.GetDockerContextNameAndHost()

	// Change the homedir temporarily
	t.Setenv("HOME", tmpHomeDir)
	t.Setenv("USERPROFILE", tmpHomeDir)
	// Set DOCKER_HOST to the same value as before, otherwise wrong Docker context may be used
	t.Setenv("DOCKER_HOST", dockerHost)
	// Set $DDEV_XDG_CONFIG_HOME to empty string, otherwise it will take precedence over $HOME
	t.Setenv("DDEV_XDG_CONFIG_HOME", "")

	// Make sure that the tmpDir/.ddev and tmpDir/.ddev/.update don't exist before we run ddev.
	_, err = os.Stat(filepath.Join(tmpHomeDir, ".ddev"))
	require.Error(t, err)
	assert.True(os.IsNotExist(err))

	out, err := exec.RunHostCommand(DdevBin, "config", "--auto")
	require.NoError(t, err, "failed to ddev config --auto, out=%v, err=%v", out, err)

	// Now global .ddev should exist
	_, err = os.Stat(filepath.Join(tmpHomeDir, ".ddev"))
	require.NoError(t, err)

	// Make sure that tmpHomeDir/.ddev/.update don't exist before we run ddev start
	tmpUpdateFilePath := filepath.Join(tmpHomeDir, ".ddev", ".update")
	_, err = os.Stat(tmpUpdateFilePath)
	require.Error(t, err)
	assert.True(os.IsNotExist(err))

	// The .update file is only created by ddev start
	out, err = exec.RunHostCommand(DdevBin, "start", "-y")
	assert.NoError(err, "failed to start, out=%v, err=%v", out, err)

	_, err = os.Stat(tmpUpdateFilePath)
	assert.NoError(err)
}

// TestCopyGlobalDdevDir checks to make sure that DDEV will use
// ddev folder in user's custom dir $DDEV_XDG_CONFIG_HOME/ddev instead of ~/.ddev
func TestCopyGlobalDdevDir(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	assert := asrt.New(t)
	origDir, _ := os.Getwd()
	tmpXdgConfigHomeDir := testcommon.CopyGlobalDdevDir(t)

	t.Cleanup(func() {
		_, err := exec.RunHostCommand(DdevBin, "poweroff")
		assert.NoError(err)
		err = os.Chdir(origDir)
		assert.NoError(err)
		testcommon.ResetGlobalDdevDir(t, tmpXdgConfigHomeDir)
	})

	err := os.Chdir(TestSites[0].Dir)
	require.NoError(t, err)

	out, err := exec.RunHostCommand(DdevBin, "config", "--auto")
	require.NoError(t, err, "failed to ddev config --auto, out=%v, err=%v", out, err)

	// Make sure that $DDEV_XDG_CONFIG_HOME/ddev/.update don't exist before we run ddev start
	tmpUpdateFilePath := filepath.Join(globalconfig.GetGlobalDdevDir(), ".update")
	_, err = os.Stat(tmpUpdateFilePath)
	require.Error(t, err)
	assert.True(os.IsNotExist(err))

	// The .update file is only created by ddev start
	out, err = exec.RunHostCommand(DdevBin, "start", "-y")
	assert.NoError(err, "failed to start, out=%v, err=%v", out, err)

	_, err = os.Stat(tmpUpdateFilePath)
	assert.NoError(err)
}

// TestGetGlobalDdevDirLocation checks to make sure that DDEV will use the
// correct location for its global config. The correct location is:
// ${DDEV_XDG_CONFIG_HOME}/ddev if DDEV_XDG_CONFIG_HOME is set (all platforms), or
// ~/.ddev if it exists or
// ~/.config/ddev if it exists on Linux/WSL2
func TestGetGlobalDdevDirLocation(t *testing.T) {
	// Test when DDEV_XDG_CONFIG_HOME is not set
	t.Setenv("DDEV_XDG_CONFIG_HOME", "")
	ddevDir := globalconfig.GetGlobalDdevDirLocation()
	// Original ~/.ddev dir location
	originalGlobalDdevDir := filepath.Join(util.GetHomeDir(), ".ddev")
	// If test runs on Linux machine, where ~/.config/ddev is used
	// if ~/.ddev does not exist:
	if nodeps.IsLinux() && !fileutil.IsDirectory(originalGlobalDdevDir) {
		linuxDdevDir := filepath.Join(util.GetHomeDir(), ".config", "ddev")
		if fileutil.IsDirectory(linuxDdevDir) {
			originalGlobalDdevDir = linuxDdevDir
		}
	}
	require.Equal(t, ddevDir, originalGlobalDdevDir)
	// Test when $DDEV_XDG_CONFIG_HOME is set (works on all platforms)
	tmpDir := testcommon.CreateTmpDir(t.Name())
	t.Cleanup(func() {
		_ = os.RemoveAll(tmpDir)
	})
	t.Setenv("DDEV_XDG_CONFIG_HOME", tmpDir)
	// Make sure that the tmpDir/ddev doesn't exist.
	_, err := os.Stat(filepath.Join(tmpDir, "ddev"))
	require.Error(t, err)
	require.True(t, os.IsNotExist(err))
	// Check that we can get the correct location
	ddevDir = globalconfig.GetGlobalDdevDirLocation()
	require.Equal(t, ddevDir, filepath.Join(tmpDir, "ddev"))
	// When $DDEV_XDG_CONFIG_HOME is not set,
	// it should use the default location
	t.Setenv("DDEV_XDG_CONFIG_HOME", "")
	ddevDir = globalconfig.GetGlobalDdevDirLocation()
	require.Equal(t, ddevDir, originalGlobalDdevDir)
}

// TestPoweroffOnNewVersion checks that a poweroff happens when a new DDEV version is deployed
func TestPoweroffOnNewVersion(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	if nodeps.IsWSL2() && dockerutil.IsDockerDesktop() {
		t.Skip("Fails on Docker Desktop because of the apparent removal of ~/.docker, skipping")
	}
	assert := asrt.New(t)
	var err error

	origDir, _ := os.Getwd()
	ensureTestSiteRunning(t, TestSites[0])
	err = os.Chdir(TestSites[0].Dir)
	assert.NoError(err)

	tmpXdgConfigHomeDir := testcommon.CopyGlobalDdevDir(t)

	// Create an extra junk project to make sure it gets shut down on our start
	junkName := t.Name() + "-tmpjunkproject"
	_, _ = exec.RunHostCommand(DdevBin, "delete", "-Oy", junkName)

	tmpJunkProjectDir := testcommon.CreateTmpDir(junkName)
	err = os.Chdir(tmpJunkProjectDir)
	assert.NoError(err)
	out, err := exec.RunHostCommand(DdevBin, "config", "--project-name", junkName)
	assert.NoError(err, "out=%s", out)
	_, err = exec.RunHostCommand(DdevBin, "start", "-y")
	assert.NoError(err)

	t.Cleanup(func() {
		err = os.Chdir(origDir)
		assert.NoError(err)

		t.Logf("attempting to remove project %s", junkName)
		out, err = exec.RunHostCommand(DdevBin, "delete", "-Oy", junkName)
		require.NoError(t, err, "failed to remove project %s, out='%s' err=%v", junkName, out, err)
		t.Logf("Output from 'ddev delete -Oy %s' was '%s'", junkName, out)

		testcommon.ResetGlobalDdevDir(t, tmpXdgConfigHomeDir)

		t.Logf("attempting to remove project files in %s", tmpJunkProjectDir)
		err = os.RemoveAll(tmpJunkProjectDir)
		if err != nil {
			t.Logf("failed to remove junk project files in %s: %v", tmpJunkProjectDir, err)
		}
	})

	apps := ddevapp.GetActiveProjects()
	activeCount := len(apps)
	assert.GreaterOrEqual(activeCount, 2)

	app, err := ddevapp.GetActiveApp("")
	require.NoError(t, err)
	oldTime, stderr, err := app.Exec(&ddevapp.ExecOpts{
		Service: "web",
		Cmd:     "date +%s",
	})
	require.NoError(t, err, "failed to run exec: %v, output='%s', stderr='%s'", err, oldTime, stderr)
	oldTime = strings.Trim(oldTime, "\r\n")
	oldTimeInt, err := strconv.ParseInt(oldTime, 10, 64)
	require.NoError(t, err)

	// Make sure we have starting version that is not v0.0
	globalconfig.DdevGlobalConfig.LastStartedVersion = "v0.1"
	err = globalconfig.WriteGlobalConfig(globalconfig.DdevGlobalConfig)
	require.NoError(t, err)
	out, err = exec.RunHostCommand(DdevBin, "start")
	require.NoError(t, err, "start failed, out='%s', err=%v", out, err)
	// ddev-ssh-agent doesn't run on Apple Container
	sshAgentExpected := !dockerutil.IsAppleContainer()
	if sshAgentExpected {
		assert.Contains(out, "ddev-ssh-agent container has been removed")
		assert.Contains(out, "ssh-agent container is running")
	}

	apps = ddevapp.GetActiveProjects()
	activeCount = len(apps)
	assert.Equal(activeCount, 1)

	// Verify that the ddev-router and ddev-ssh-agent have been newly created
	routerC, err := dockerutil.FindContainerByName("ddev-router")
	require.NoError(t, err)
	require.NotEmpty(t, routerC)
	routerCreateTime := (*routerC).Created

	// router and ssh-agent should have been created within after we started the new project
	assert.GreaterOrEqual(routerCreateTime, oldTimeInt)
	if sshAgentExpected {
		sshC, err := dockerutil.FindContainerByName("ddev-ssh-agent")
		require.NoError(t, err)
		require.NotEmpty(t, sshC)
		assert.GreaterOrEqual((*sshC).Created, oldTimeInt)
	}
}

// TestNoPoweroffPromptWhenStopped checks that poweroff prompt is skipped when containers are already stopped
func TestNoPoweroffPromptWhenStopped(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	if !nodeps.IsLinux() {
		t.Skip("No need to test except on Linux")
	}
	var err error

	origDir, _ := os.Getwd()

	tmpXdgConfigHomeDir := testcommon.CopyGlobalDdevDir(t)

	// Create a test project
	testName := t.Name() + "-testproject"
	_, _ = exec.RunHostCommand(DdevBin, "delete", "-Oy", testName)

	tmpTestProjectDir := testcommon.CreateTmpDir(testName)
	err = os.Chdir(tmpTestProjectDir)
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = os.Chdir(origDir)

		t.Logf("attempting to remove project %s", testName)
		_, _ = exec.RunHostCommand(DdevBin, "delete", "-Oy", testName)

		testcommon.ResetGlobalDdevDir(t, tmpXdgConfigHomeDir)

		_ = os.RemoveAll(tmpTestProjectDir)
	})

	// Configure and start a project
	out, err := exec.RunHostCommand(DdevBin, "config", "--project-name", testName, "--project-type", "php")
	require.NoError(t, err, "out=%s", out)
	_, err = exec.RunHostCommand(DdevBin, "start", "-y")
	require.NoError(t, err)

	// Now poweroff all containers
	out, err = exec.RunHostCommand(DdevBin, "poweroff")
	require.NoError(t, err, "poweroff failed: %v, output=%s", err, out)

	// Verify no containers are running
	apps := ddevapp.GetActiveProjects()
	require.Equal(t, 0, len(apps), "Expected no active projects after poweroff")

	sshAgent, _ := dockerutil.FindContainerByName("ddev-ssh-agent")
	require.Nil(t, sshAgent, "Expected ddev-ssh-agent to be stopped")

	router, _ := dockerutil.FindContainerByName("ddev-router")
	require.Nil(t, router, "Expected ddev-router to be stopped")

	// Set a different version to trigger the version check
	globalconfig.DdevGlobalConfig.LastStartedVersion = "v0.1"
	err = globalconfig.WriteGlobalConfig(globalconfig.DdevGlobalConfig)
	require.NoError(t, err)

	// Start should NOT prompt for poweroff since everything is already stopped
	out, err = exec.RunHostCommand(DdevBin, "start", "-y")
	require.NoError(t, err, "start failed, out='%s', err=%v", out, err)

	// The output should NOT contain the poweroff-related messages
	require.NotContains(t, out, "May I do `ddev poweroff`", "Should not prompt for poweroff when containers already stopped")
	require.NotContains(t, out, "ddev-ssh-agent container has been removed", "Should not show poweroff messages when containers already stopped")

	// Verify project started successfully
	apps = ddevapp.GetActiveProjects()
	require.Equal(t, 1, len(apps), "Expected one active project after start")
}

// TestLastStartedVersionUpdatedByAnyStart checks that last_started_version is recorded
// by every command that starts containers, not just `ddev start`, and that it is
// recorded even when confirmation is skipped with `-y`.
// See https://github.com/ddev/ddev/issues/8520
func TestLastStartedVersionUpdatedByAnyStart(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	if !nodeps.IsLinux() {
		t.Skip("No need to test except on Linux")
	}
	origDir, _ := os.Getwd()

	tmpXdgConfigHomeDir := testcommon.CopyGlobalDdevDir(t)

	testName := t.Name() + "-testproject"
	_, _ = exec.RunHostCommand(DdevBin, "delete", "-Oy", testName)

	tmpTestProjectDir := testcommon.CreateTmpDir(testName)
	err := os.Chdir(tmpTestProjectDir)
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = os.Chdir(origDir)

		t.Logf("attempting to remove project %s", testName)
		_, _ = exec.RunHostCommand(DdevBin, "delete", "-Oy", testName)

		testcommon.ResetGlobalDdevDir(t, tmpXdgConfigHomeDir)

		_ = os.RemoveAll(tmpTestProjectDir)
	})

	out, err := exec.RunHostCommand(DdevBin, "config", "--project-name", testName, "--project-type", "php")
	require.NoError(t, err, "out=%s", out)

	// Power off first so that the version checks below never find containers to
	// offer a poweroff for; this test is about recording, not about the prompt.
	out, err = exec.RunHostCommand(DdevBin, "poweroff")
	require.NoError(t, err, "poweroff failed, out='%s'", out)

	// `ddev start -y` has to record the version, otherwise every later command
	// asks about the same upgrade again.
	setLastStartedVersion(t, "v0.1")
	out, err = exec.RunHostCommand(DdevBin, "start", "-y")
	require.NoError(t, err, "start failed, out='%s'", out)
	require.NotEqual(t, "v0.1", readLastStartedVersion(t), "`ddev start -y` should have recorded last_started_version")

	// `ddev exec` starts a stopped project, so it has to record the version too.
	out, err = exec.RunHostCommand(DdevBin, "poweroff")
	require.NoError(t, err, "poweroff failed, out='%s'", out)

	setLastStartedVersion(t, "v0.1")
	out, err = exec.RunHostCommand(DdevBin, "exec", "ls")
	require.NoError(t, err, "exec failed, out='%s'", out)
	require.NotEqual(t, "v0.1", readLastStartedVersion(t), "`ddev exec` should have recorded last_started_version")

	// The project is running now, so a stale last_started_version would make this
	// start prompt for (and, non-interactively, do) a poweroff.
	out, err = exec.RunHostCommand(DdevBin, "start")
	require.NoError(t, err, "start failed, out='%s'", out)
	require.NotContains(t, out, "You seem to have a new DDEV version", "Should not report an upgrade already recorded by `ddev exec`")
	require.NotContains(t, out, "May I do `ddev poweroff`", "Should not prompt for poweroff after `ddev exec` recorded the version")
}

// setLastStartedVersion writes last_started_version into the global config
func setLastStartedVersion(t *testing.T, version string) {
	t.Helper()
	require.NoError(t, globalconfig.ReadGlobalConfig())
	globalconfig.DdevGlobalConfig.LastStartedVersion = version
	require.NoError(t, globalconfig.WriteGlobalConfig(globalconfig.DdevGlobalConfig))
}

// readLastStartedVersion re-reads last_started_version from the global config
func readLastStartedVersion(t *testing.T) string {
	t.Helper()
	require.NoError(t, globalconfig.ReadGlobalConfig())
	return globalconfig.DdevGlobalConfig.LastStartedVersion
}

// ensureTestSiteRunning makes sure site is running and listed in the global
// project list, starting it only when needed.
func ensureTestSiteRunning(t *testing.T, site testcommon.TestSite) *ddevapp.DdevApp {
	t.Helper()
	app, err := ddevapp.NewApp(site.Dir, false)
	require.NoError(t, err)
	if status, _ := app.SiteStatus(); status != ddevapp.SiteRunning || (app.IsMutagenEnabled() && !ddevapp.MutagenSyncExists(app)) {
		err = app.Start()
		require.NoError(t, err)
	} else {
		err = app.UpdateGlobalProjectList()
		require.NoError(t, err)
	}
	return app
}

// ensureTestSiteListed makes sure site is registered in the global project list.
func ensureTestSiteListed(t *testing.T, site testcommon.TestSite) *ddevapp.DdevApp {
	t.Helper()
	app, err := ddevapp.NewApp(site.Dir, false)
	require.NoError(t, err)
	err = app.UpdateGlobalProjectList()
	require.NoError(t, err)
	return app
}

// addSites runs `ddev start` on the test apps
func addSites() error {
	output.UserOut.Debugln("Removing any existing TestSites")
	for _, site := range TestSites {
		// Make sure the site is gone in case it was hanging around
		_, _ = exec.RunHostCommand(DdevBin, "stop", "-RO", site.Name)
	}
	output.UserOut.Debugln("Starting TestSites")
	origDir, _ := os.Getwd()
	defer func() {
		_ = os.Chdir(origDir)
	}()
	for _, site := range TestSites {
		err := os.Chdir(site.Dir)
		if err != nil {
			output.UserErr.Fatalf("Failed to Chdir to %v", site.Dir)
		}
		out, err := exec.RunHostCommand(DdevBin, "start", "-y")
		if err != nil {
			output.UserErr.Fatalln("Error Output from ddev start:", out, "err:", err)
		}
	}
	return nil
}

// removeSites runs `ddev remove` on the test apps
func removeSites() {
	for _, site := range TestSites {
		_ = site.Chdir()

		args := []string{"stop", "-RO"}
		out, err := exec.RunCommand(DdevBin, args)
		if err != nil {
			output.UserErr.Errorf("Failed to run ddev remove -RO command, err: %v, output: %s\n", err, out)
		}
	}
}

// TestCanRunWithoutDocker tests which command lines skip the Docker check
func TestCanRunWithoutDocker(t *testing.T) {
	tests := map[string]bool{
		"":                                      true,
		"-j":                                    true,
		"help":                                  true,
		"help start":                            true,
		"version":                               true,
		"config --project-type=php":             true,
		"config global --simple-formatting":     true,
		"hostname --check example.ddev.site":    true,
		"utility download-ddev --stable":        true,
		"ut download-ddev --head":               true,
		"-j debug download-ddev --pr 1":         true,
		"completion bash":                       true,
		"utility diagnose":                      true,
		"utility instrumentation flush":         true,
		"aliases":                               true,
		"add-on list":                           true,
		"add-on search redis":                   true,
		"tui":                                   true,
		"describe":                              true,
		"st -j":                                 true,
		"dotenv get .env --foo":                 true,
		"utility configyaml":                    true,
		"utility check-custom-config":           true,
		"add-on get ddev/ddev-redis":            false,
		"utility compose-config":                false,
		"xhgui status":                          false,
		"utility":                               true,
		"auth":                                  true,
		"mutagen":                               true,
		"dotenv global get --foo":               true,
		"utility instrumentation clean":         true,
		"auth ssh":                              false,
		"mutagen sync list":                     false,
		"utility rebuild":                       false,
		"utility test":                          false,
		"start":                                 false,
		"-j list":                               true,
		"ls --active-only":                      true,
		"composer download-ddev":                false,
		"utility tls-diagnose":                  true,
		"utility port-diagnose":                 true,
		"utility mutagen sync list":             true,
		"mutagen version":                       true,
		"utility dockercheck":                   true,
		"utility hyperlink https://example.com": true,
	}
	RootCmd.InitDefaultHelpCmd()
	RootCmd.InitDefaultCompletionCmd()
	for args, expected := range tests {
		cmd, _, err := RootCmd.Find(strings.Fields(args))
		require.NoError(t, err, "ddev %s", args)
		require.Equal(t, expected, canRunWithoutDocker(cmd), "ddev %s", args)
	}
}
