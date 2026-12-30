package cmd

import (
	"fmt"
	"net/url"
	"os"
	osexec "os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/testcommon"
	"github.com/ddev/ddev/pkg/util"
	"github.com/ddev/ddev/pkg/versionconstants"
	asrt "github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCustomCommands does basic checks to make sure custom commands work OK.
func TestCustomCommands(t *testing.T) {
	testcommon.SkipUnlessDefaultEnvironment(t)
	assert := asrt.New(t)
	runTime := util.TimeTrackC(t.Name())

	origDir, _ := os.Getwd()

	site := TestSites[0]
	err := os.Chdir(site.Dir)
	require.NoError(t, err)

	app, err := ddevapp.NewApp("", false)
	assert.NoError(err)

	tmpXdgConfigHomeDir := testcommon.CopyGlobalDdevDir(t)

	testdataCustomCommandsDir := filepath.Join(origDir, "testdata", t.Name())

	origType := app.Type
	t.Cleanup(func() {
		err = os.Chdir(origDir)
		assert.NoError(err)
		err = app.Stop(true, false)
		assert.NoError(err)
		testcommon.ResetGlobalDdevDir(t, tmpXdgConfigHomeDir)
		runTime()
		app.Type = origType
		err = app.WriteConfig()
		assert.NoError(err)
		_ = fileutil.PurgeDirectory(filepath.Join(site.Dir, ".ddev", "commands"))
	})
	// We must start the app before copying commands, so they don't get copied over
	err = app.Start()
	require.NoError(t, err)

	tmpHomeGlobalCommandsDir := filepath.Join(globalconfig.GetGlobalDdevDir(), "commands")
	err = os.RemoveAll(tmpHomeGlobalCommandsDir)
	assert.NoError(err)

	projectCommandsDir := app.GetConfigPath("commands")
	err = fileutil.CopyDir(filepath.Join(testdataCustomCommandsDir, "global_commands"), tmpHomeGlobalCommandsDir)
	require.NoError(t, err)

	// Must sync our added commands before using them.
	err = app.MutagenSyncFlush()
	assert.NoError(err)

	// We need to run some assertions outside of the context of a project first
	err = os.Chdir(tmpXdgConfigHomeDir)
	require.NoError(t, err)

	// Check that only global host commands with the XXX annotation display here
	out, err := exec.RunHostCommand(DdevBin)
	assert.NoError(err)
	assert.Contains(out, "testhostglobal-noproject global (global shell host container command)")
	assert.NotContains(out, "testhostcmd project (shell host container command)")
	assert.NotContains(out, "testwebcmd project (shell web container command)")
	assert.NotContains(out, "testhostglobal global (global shell host container command)")
	assert.NotContains(out, "testwebglobal global (global shell web container command)")
	assert.NotContains(out, "testhostcmd global")
	assert.NotContains(out, "testwebcmd global")
	assert.NotContains(out, "not-a-command")

	out, err = exec.RunHostCommand(DdevBin, "testhostglobal-noproject", "hostarg1", "hostarg2", "--hostflag1")
	assert.NoError(err)
	expectedHost, _ := os.Hostname()
	assert.Contains(out, fmt.Sprintf("%s was executed with args=hostarg1 hostarg2 --hostflag1 on host %s", "testhostglobal-noproject", expectedHost))

	// The remaining assertions will be performed inside the project dir
	err = os.Chdir(site.Dir)
	require.NoError(t, err)

	out, err = exec.RunHostCommand(DdevBin, "utility", "fix-commands")
	require.NoError(t, err, "failed to run ddev utility fix-commands, out='%s', err=%v", out, err)
	out, err = exec.RunHostCommand(DdevBin)
	require.NoError(t, err, "failed to run DDEV command, output='%s', err=%v", out, err)
	assert.Contains(out, "mysql client in db container")

	// Test the `ddev mysql` command with stdin
	inputFile := filepath.Join(testdataCustomCommandsDir, "select99.sql")
	f, err := os.Open(inputFile)
	require.NoError(t, err)
	t.Cleanup(func() {
		err = f.Close()
		assert.NoError(err)
	})
	command := osexec.Command(DdevBin, "mysql")
	command.Stdin = f
	byteOut, err := command.CombinedOutput()
	require.NoError(t, err, "Failed ddev mysql; output=%v", string(byteOut))
	assert.Contains(string(byteOut), "99\n99\n")

	err = os.RemoveAll(projectCommandsDir)
	assert.NoError(err)

	// Now copy a project commands and global commands and make sure they show up and execute properly
	err = fileutil.CopyDir(filepath.Join(testdataCustomCommandsDir, "project_commands"), projectCommandsDir)
	assert.NoError(err)
	_, _ = exec.RunHostCommand(DdevBin, "utility", "fix-commands")

	// Must sync our added in-container commands before using them.
	err = app.MutagenSyncFlush()
	assert.NoError(err)

	out, err = exec.RunHostCommand(DdevBin)
	assert.NoError(err)
	assert.Contains(out, "testhostglobal-noproject global (global shell host container command)")
	assert.Contains(out, "testhostcmd project (shell host container command)")
	assert.Contains(out, "testwebcmd project (shell web container command)")
	assert.Contains(out, "testhostglobal global (global shell host container command)")
	assert.Contains(out, "testwebglobal global (global shell web container command)")
	assert.NotContains(out, "testhostcmd global") //the global testhostcmd should have been overridden by the project one
	assert.NotContains(out, "testwebcmd global")  //the global testwebcmd should have been overridden by the project one
	assert.NotContains(out, "not-a-command")

	// Have to do app.Start() because commands are copied into containers on start
	err = app.Start()
	require.NoError(t, err)
	for _, c := range []string{"testhostcmd", "testhostglobal", "testhostglobal-noproject", "testwebcmd", "testwebglobal"} {
		out, err = exec.RunHostCommand(DdevBin, c, "hostarg1", "hostarg2", "--hostflag1")
		if err != nil {
			userHome, err := os.UserHomeDir()
			assert.NoError(err)
			globalDdevDir := globalconfig.GetGlobalDdevDir()
			homeEnv := os.Getenv("HOME")
			t.Errorf("userHome=%s, globalDdevDir=%s, homeEnv=%s", userHome, globalDdevDir, homeEnv)
			t.Errorf("Failed to run ddev %s: %v, home=%s output=%s", c, err, userHome, out)
			out, err = exec.RunHostCommand("ls", "-lR", globalDdevDir, "commands")
			assert.NoError(err)
			t.Errorf("Commands dir: %s", out)
		}
		expectedHost, _ := os.Hostname()
		if !strings.Contains(c, "host") {
			expectedHost = site.Name + "-web"
		}
		assert.Contains(out, fmt.Sprintf("%s was executed with args=hostarg1 hostarg2 --hostflag1 on host %s", c, expectedHost))
	}

	// Test line breaks in examples
	c := "testhostcmd"
	out, err = exec.RunHostCommand(DdevBin, "help", c)
	assert.NoError(err, "Failed to run ddev %s %s", "help", c)
	assert.Contains(out, "Examples:\n  ddev testhostcmd\n  ddev testhostcmd -h")

	// Test flags are imported from comments
	c = "testhostcmdflags"
	out, err = exec.RunHostCommand(DdevBin, c, "--test")
	expectedHost, _ = os.Hostname()
	assert.NoError(err, "Failed to run ddev %s %v", c, "--test")
	assert.Contains(out, fmt.Sprintf("%s was executed with args=--test on host %s", c, expectedHost))

	out, err = exec.RunHostCommand(DdevBin, "help", c)
	assert.NoError(err, "Failed to run ddev %s %v", "help", c)
	assert.Contains(out, "  -t, --test[=true|false]   Usage of test")

	// Tests with app type PHP
	app.Type = nodeps.AppTypePHP
	err = app.WriteConfig()
	assert.NoError(err)

	// Make sure that all the official ddev-provided custom commands are usable by checking help
	for _, c := range []string{"launch", "phpmyadmin", "xdebug"} {
		_, err = exec.RunHostCommand(DdevBin, c, "-h")
		assert.NoError(err, "Failed to run ddev %s -h", c)
	}

	for _, c := range []string{"mariadb", "mysql", "npm", "php", "yarn"} {
		_, err = exec.RunHostCommand(DdevBin, c, "--version")
		assert.NoError(err, "Failed to run ddev %s --version", c)
	}
	// The various CMS commands should not be available here
	for _, c := range []string{"artisan", "art", "cake", "dr", "drush", "magento", "maho", "typo3", "wp"} {
		_, err = exec.RunHostCommand(DdevBin, c, "-h")
		assert.Error(err, "found command %s when it should not have been there (no error) app.Type=%s", c, app.Type)
	}

	// asterios commands should only be available for type asterios
	app.Type = nodeps.AppTypeAsterios
	_ = app.WriteConfig()
	_, _ = exec.RunHostCommand(DdevBin)
	err = app.MutagenSyncFlush()
	assert.NoError(err)
	for _, c := range []string{"asterios"} {
		_, err = exec.RunHostCommand(DdevBin, "help", c)
		assert.NoError(err)
	}

	// TYPO3 commands should only be available for type typo3
	app.Type = nodeps.AppTypeTYPO3
	_ = app.WriteConfig()

	_, _ = exec.RunHostCommand(DdevBin, "utility", "fix-commands")
	err = app.MutagenSyncFlush()
	assert.NoError(err)
	for _, c := range []string{"typo3"} {
		_, err = exec.RunHostCommand(DdevBin, "help", c)
		assert.NoError(err)
	}

	// Drupal commands should be available for type drupal/backdrop projects
	for _, drupalType := range []string{nodeps.AppTypeDrupal7, nodeps.AppTypeDrupal8, nodeps.AppTypeDrupal9, nodeps.AppTypeDrupal10, nodeps.AppTypeDrupal11, nodeps.AppTypeDrupal12, nodeps.AppTypeBackdrop} {
		app.Type = drupalType
		_ = app.WriteConfig()
		_, _ = exec.RunHostCommand(DdevBin)
		err = app.MutagenSyncFlush()
		assert.NoError(err)

		for _, c := range []string{"drush"} {
			_, err = exec.RunHostCommand(DdevBin, "help", c)
			assert.NoError(err)
		}
	}

	// New Drupal commands in drupal11/12+
	for _, drupalType := range []string{nodeps.AppTypeDrupal, nodeps.AppTypeDrupal12, nodeps.AppTypeDrupal11} {
		app.Type = drupalType
		_ = app.WriteConfig()
		_, _ = exec.RunHostCommand(DdevBin)
		err = app.MutagenSyncFlush()
		assert.NoError(err)

		for _, c := range []string{"dr"} {
			_, err = exec.RunHostCommand(DdevBin, "help", c)
			assert.NoError(err)
		}
	}

	// Laravel commands should only be available for type laravel
	app.Type = nodeps.AppTypeLaravel
	_ = app.WriteConfig()
	_, _ = exec.RunHostCommand(DdevBin)
	err = app.MutagenSyncFlush()
	assert.NoError(err)
	for _, c := range []string{"artisan", "art", "pint"} {
		_, err = exec.RunHostCommand(DdevBin, "help", c)
		assert.NoError(err)
	}

	// Symfony commands should only be available for type symfony
	app.Type = nodeps.AppTypeSymfony
	_ = app.WriteConfig()
	_, _ = exec.RunHostCommand(DdevBin)
	err = app.MutagenSyncFlush()
	assert.NoError(err)
	for _, c := range []string{"console"} {
		_, err = exec.RunHostCommand(DdevBin, "help", c)
		assert.NoError(err)
	}

	// Shopware 6 commands should only be available for type shopware6
	app.Type = nodeps.AppTypeShopware6
	_ = app.WriteConfig()
	_, _ = exec.RunHostCommand(DdevBin)
	err = app.MutagenSyncFlush()
	assert.NoError(err)
	for _, c := range []string{"console"} {
		_, err = exec.RunHostCommand(DdevBin, "help", c)
		assert.NoError(err)
	}

	// WordPress commands should only be available for type wordpress
	app.Type = nodeps.AppTypeWordPress
	_ = app.WriteConfig()
	_, _ = exec.RunHostCommand(DdevBin)
	err = app.MutagenSyncFlush()
	assert.NoError(err)
	for _, c := range []string{"wp"} {
		_, err = exec.RunHostCommand(DdevBin, "help", c)
		assert.NoError(err, "expected to find command %s for app.Type=%s", c, app.Type)
	}

	// Craft CMS commands should only be available for type craftcms
	app.Type = nodeps.AppTypeCraftCms
	_ = app.WriteConfig()
	_, _ = exec.RunHostCommand(DdevBin)
	err = app.MutagenSyncFlush()
	assert.NoError(err)
	for _, c := range []string{"craft"} {
		_, err = exec.RunHostCommand(DdevBin, "help", c)
		assert.NoError(err)
	}

	// CakePHP commands should only be available for type cakephp
	app.Type = nodeps.AppTypeCakePHP
	_ = app.WriteConfig()
	_, _ = exec.RunHostCommand(DdevBin)
	err = app.MutagenSyncFlush()
	assert.NoError(err)
	for _, c := range []string{"cake"} {
		_, err = exec.RunHostCommand(DdevBin, "help", c)
		assert.NoError(err)
	}

	// CodeIgniter commands should only be available for type codeigniter
	app.Type = nodeps.AppTypeCodeIgniter
	_ = app.WriteConfig()
	_, _ = exec.RunHostCommand(DdevBin)
	err = app.MutagenSyncFlush()
	assert.NoError(err)
	for _, c := range []string{"spark"} {
		_, err = exec.RunHostCommand(DdevBin, "help", c)
		assert.NoError(err)
	}

	// Maho commands should only be available for type maho
	app.Type = nodeps.AppTypeMaho
	_ = app.WriteConfig()
	_, _ = exec.RunHostCommand(DdevBin)
	err = app.MutagenSyncFlush()
	assert.NoError(err)
	for _, c := range []string{"maho"} {
		_, err = exec.RunHostCommand(DdevBin, "help", c)
		assert.NoError(err)
	}

	// Make sure that the non-command stuff we installed has been copied into the web container
	for _, f := range []string{".gitattributes", "db/mysqldump.example", "db/README.txt", "web/README.txt"} {
		filePathInContainer := path.Join(ddevapp.GlobalCommandsContainerDir, f)
		out, err = exec.RunHostCommand(DdevBin, "exec", "[ -f "+filePathInContainer+" ] && exit 0 || exit 1")
		require.NoError(t, err, filePathInContainer+" does not exist, output=%s", out)
	}

	// Make sure that the non-command stuff we installed is in project commands dir
	for _, f := range []string{".gitattributes", "db/README.txt", "host/README.txt", "web/README.txt"} {
		assert.FileExists(filepath.Join(projectCommandsDir, f))
	}

	// Make sure that the old launch, mysql, and xdebug commands aren't in the project directory
	for _, command := range []string{"db/mysql", "host/launch", "web/xdebug"} {
		cmdPath := app.GetConfigPath(filepath.Join("commands", command))
		assert.False(fileutil.FileExists(cmdPath), "file %s exists but it should not", cmdPath)
	}
}

// TestCustomCommandModePreserved verifies that a ddev invocation makes custom
// commands executable without dropping group-write or ACLs.
// See https://github.com/ddev/ddev/issues/9031.
func TestCustomCommandModePreserved(t *testing.T) {
	if nodeps.IsWindows() {
		t.Skip("Windows has no executable permission bits")
	}
	origDir, err := os.Getwd()
	require.NoError(t, err)
	testDir := testcommon.CreateTmpDir(t.Name())
	t.Cleanup(func() {
		_ = os.Chdir(origDir)
		_ = os.RemoveAll(testDir)
	})
	err = os.Chdir(testDir)
	require.NoError(t, err)

	app, err := ddevapp.NewApp(testDir, true)
	require.NoError(t, err)
	app.Name = strings.ToLower(t.Name())
	err = app.WriteConfig()
	require.NoError(t, err)

	commandDir := app.GetConfigPath(filepath.Join("commands", "host"))
	err = os.MkdirAll(filepath.Join(commandDir, "autocomplete"), 0755)
	require.NoError(t, err)
	files := []struct {
		name       string
		mode, want os.FileMode
	}{
		{"testmode775", 0775, 0775},
		{"testmode664", 0664, 0775},
		{"testmode644", 0644, 0755},
		{"testmode700", 0700, 0700},
		{"testmode000", 0000, 0500},
		{filepath.Join("autocomplete", "testmode775"), 0775, 0775},
	}
	for _, f := range files {
		p := filepath.Join(commandDir, f.name)
		err = os.WriteFile(p, []byte("#!/usr/bin/env bash\n\necho test\n"), 0644)
		require.NoError(t, err)
		// WriteFile applies the umask, Chmod does not.
		err = os.Chmod(p, f.mode)
		require.NoError(t, err)
	}

	_, err = exec.RunHostCommand(DdevBin, "version")
	require.NoError(t, err)

	for _, f := range files {
		si, err := os.Stat(filepath.Join(commandDir, f.name))
		require.NoError(t, err)
		require.Equal(t, f.want, si.Mode().Perm(), "mode of %s, was %o", f.name, f.mode)
	}
}

// TestCustomCommandContainerUser verifies that a custom command targeting a
// service with x-ddev.container-user configured runs as that user by default,
// matching `ddev ssh` and `ddev exec`.
// See https://github.com/ddev/ddev/issues/8806.
func TestCustomCommandContainerUser(t *testing.T) {
	testcommon.SkipUnlessDefaultEnvironment(t)
	assert := asrt.New(t)
	origDir, err := os.Getwd()
	require.NoError(t, err)

	testDir := testcommon.CreateTmpDir(t.Name())
	err = os.Chdir(testDir)
	require.NoError(t, err)

	app, err := ddevapp.NewApp(testDir, true)
	require.NoError(t, err)
	app.Name = strings.ToLower(t.Name())
	err = app.WriteConfig()
	require.NoError(t, err)

	composeContent := fmt.Sprintf(`
services:
  container-user-svc:
    container_name: ddev-${DDEV_SITENAME}-container-user-svc
    image: %s:%s
    x-ddev:
      container-user: www-data
    init: true
    command: ["sleep", "infinity"]
    labels:
      com.ddev.approot: ${DDEV_APPROOT}
      com.ddev.site-name: ${DDEV_SITENAME}
    restart: "no"
    healthcheck:
      test: "true"
    volumes:
      - .:/mnt/ddev_config:ro
`, versionconstants.WebImg, versionconstants.WebTag)
	err = os.WriteFile(app.GetConfigPath("docker-compose.container-user-svc.yaml"), []byte(composeContent), 0644)
	require.NoError(t, err)

	commandDir := app.GetConfigPath(filepath.Join("commands", "container-user-svc"))
	err = os.MkdirAll(commandDir, 0755)
	require.NoError(t, err)
	script := "#!/usr/bin/env bash\n\n## Description: containeruserwhoami test\n## Usage: containeruserwhoami\n## Example: \"ddev containeruserwhoami\"\n\nid -un\n"
	err = os.WriteFile(filepath.Join(commandDir, "containeruserwhoami"), []byte(script), 0755)
	require.NoError(t, err)

	err = app.Start()
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = app.Stop(true, false)
		_ = os.Chdir(origDir)
		_ = os.RemoveAll(testDir)
	})

	out, err := exec.RunHostCommand(DdevBin, "containeruserwhoami")
	require.NoError(t, err, "output: %s", out)
	assert.Equal("www-data", strings.TrimSpace(out))
}

// TestDrupalDrAndDrushCommands checks the URL that `ddev dr` gets, and that
// `ddev drush` points to `ddev dr` only when drush is the Drush 15 stub.
func TestDrupalDrAndDrushCommands(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	origDir, _ := os.Getwd()
	testDir := testcommon.CreateTmpDir(t.Name())
	require.NoError(t, os.Chdir(testDir))

	app, err := ddevapp.NewApp(testDir, false)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = os.Chdir(origDir)
		_ = app.Stop(true, false)
		_ = os.RemoveAll(testDir)
	})
	app.Type = nodeps.AppTypeDrupal12
	require.NoError(t, app.WriteConfig())

	binDir := filepath.Join(testDir, "vendor", "bin")
	require.NoError(t, os.MkdirAll(binDir, 0755))
	writeScript := func(name string, body string) {
		err := os.WriteFile(filepath.Join(binDir, name), []byte("#!/usr/bin/env sh\n"+body+"\n"), 0755)
		require.NoError(t, err)
	}
	writeScript("dr", `echo "uri=${DRUPAL_URI}"`)
	writeScript("drush", `echo 'Instead of calling drush, call dr. See https://weitzman.github.io/blog/drush-15' >&2; exit 1`)

	require.NoError(t, app.Start())

	out, err := exec.RunHostCommand(DdevBin, "dr", "uli")
	require.NoError(t, err, "output=%s", out)
	require.Contains(t, out, "uri="+app.GetPrimaryURL())

	out, err = exec.RunHostCommand(DdevBin, "drush", "uli")
	require.Error(t, err)
	require.Contains(t, out, "Use 'ddev dr' instead")

	// An older drush that fails for another reason must not mention ddev dr
	writeScript("drush", `echo "older drush failed: $*" >&2; exit 3`)
	require.NoError(t, app.MutagenSyncFlush())
	out, err = exec.RunHostCommand(DdevBin, "drush", "uli")
	require.Error(t, err)
	require.Contains(t, out, "older drush failed: uli")
	require.NotContains(t, out, "ddev dr")
}

// TestLaunchCommand tests that the launch command behaves all the ways it should behave
func TestLaunchCommand(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	assert := asrt.New(t)

	origDir, _ := os.Getwd()
	// Create a temporary directory and switch to it.
	testDir := testcommon.CreateTmpDir(t.Name())
	err := os.Chdir(testDir)
	assert.NoError(err)

	t.Setenv("DDEV_DEBUG", "true")
	app, err := ddevapp.NewApp(testDir, false)
	require.NoError(t, err)
	err = app.WriteConfig()
	require.NoError(t, err)
	t.Cleanup(func() {
		err = os.Chdir(origDir)
		assert.NoError(err)
		err = app.Stop(true, false)
		assert.NoError(err)
		_ = os.RemoveAll(testDir)
	})

	// primaryURLWithoutPort is the primary URL with any router port stripped off,
	// since GetPrimaryURL() includes the port when it's non-default (for example
	// when global router-https-port is set to something other than 443).
	parsedPrimaryURL, err := url.Parse(app.GetPrimaryURL())
	require.NoError(t, err)
	primaryURLWithoutPort := parsedPrimaryURL.Scheme + "://" + parsedPrimaryURL.Hostname()
	app.RouterHTTPPort = "8088"
	app.RouterHTTPSPort = "8448"
	app.MailpitHTTPPort = "18025"
	app.MailpitHTTPSPort = "18026"
	// These ports contain 8448 and 8088, which must not match them
	app.WebExtraExposedPorts = []ddevapp.WebExposedPort{
		{Name: "vite", WebContainerPort: 5173, HTTPPort: 18448, HTTPSPort: 18088},
	}
	err = app.WriteConfig()
	assert.NoError(err)
	err = app.Start()
	require.NoError(t, err)

	hostHTTPPort, err := app.GetPublishedPort("web")
	require.NoError(t, err)

	desc, err := app.Describe(false)
	require.NoError(t, err)
	cases := map[string]string{
		"":                                 app.GetPrimaryURL(),
		"-m":                               desc["mailpit_https_url"].(string),
		"path":                             app.GetPrimaryURL() + "/path",
		"nested/path":                      app.GetPrimaryURL() + "/nested/path",
		"/path-with-slash":                 app.GetPrimaryURL() + "/path-with-slash",
		app.GetPrimaryURL() + "/full-path": app.GetPrimaryURL() + "/full-path",
		"http://example.com":               "http://example.com",
		"https://example.com:443/test":     "https://example.com:443/test",
		":8088":                            desc["httpurl"].(string),
		":8088/http-port-path":             desc["httpurl"].(string) + "/http-port-path",
		":8448":                            desc["httpsurl"].(string),
		":8448/https-port-path":            desc["httpsurl"].(string) + "/https-port-path",
		":18025":                           "http://" + app.GetHostname() + ":18025",
		":18026":                           "https://" + app.GetHostname() + ":18026",
		":18448":                           "http://" + app.GetHostname() + ":18448",
		":18088":                           "https://" + app.GetHostname() + ":18088",
		":18448/http-port-path":            "http://" + app.GetHostname() + ":18448/http-port-path",
		// not a router port, only in the host_http_url that describe shows
		fmt.Sprintf(":%d", hostHTTPPort): fmt.Sprintf("http://%s:%d", app.GetHostname(), hostHTTPPort),
		// if it is impossible to determine the http/https scheme, the default site protocol should be used
		":3000":                     primaryURLWithoutPort + ":3000",
		":3000/with-default-scheme": "https://" + app.GetHostname() + ":3000/with-default-scheme",
	}
	if nodeps.IsWindows() {
		// Git-Bash converts single forward slashes to a Windows path
		// Escape it with a second slash, see https://stackoverflow.com/q/58677021
		cases["//path-with-slash"] = app.GetPrimaryURL() + "/path-with-slash"
		delete(cases, "/path-with-slash")
	}
	if app.CanUseHTTPOnly() {
		cases["-m"] = desc["mailpit_url"].(string)
		cases[":3000/with-default-scheme"] = "http://" + app.GetHostname() + ":3000/with-default-scheme"
	}
	for partialCommand, expect := range cases {
		// Try with the base URL, simplest case
		c := DdevBin + `  launch ` + partialCommand + ` | awk '/FULLURL/ {print $2}'`
		out, err := exec.RunHostCommand("bash", "-c", c)
		out = strings.Trim(out, "\r\n")
		assert.NoError(err, `couldn't run "%s"", output=%s`, c, out)
		assert.Equal(expect, out, "output of %s is incorrect with app.RouterHTTPSPort=%s: %s", c, app.RouterHTTPSPort, out)
	}

	// --print-url and DDEV_LAUNCH_PRINT_URL=true print the URL without global
	// debug logging (DDEV_DEBUG off): the output is exactly the URL itself,
	// no FULLURL prefix, no util.Debug timestamps, no browser attempt.
	t.Setenv("DDEV_DEBUG", "")

	t.Setenv("DDEV_LAUNCH_PRINT_URL", "true")
	c := DdevBin + ` launch`
	out, err := exec.RunHostCommand("bash", "-c", c)
	out = strings.Trim(out, "\r\n")
	assert.NoError(err, `couldn't run "%s", output=%s`, c, out)
	assert.Equal(app.GetPrimaryURL(), out, "DDEV_LAUNCH_PRINT_URL=true should print exactly the URL without DDEV_DEBUG, got: %s", out)

	t.Setenv("DDEV_LAUNCH_PRINT_URL", "")
	c = DdevBin + ` launch --print-url`
	out, err = exec.RunHostCommand("bash", "-c", c)
	out = strings.Trim(out, "\r\n")
	assert.NoError(err, `couldn't run "%s", output=%s`, c, out)
	assert.Equal(app.GetPrimaryURL(), out, "--print-url should print exactly the URL without DDEV_DEBUG, got: %s", out)

	// The "&" is escaped in the JSON that the script reads
	externalURL := "https://external.example.com/?a=1&b=2"
	app.ExternalURLs = map[string]string{"18448": externalURL, "8088": "https://primary.example.com", "18025": "https://proxy.example.com/18025/"}
	err = app.WriteConfig()
	require.NoError(t, err)
	for target, expect := range map[string]string{"": "https://primary.example.com", "path": "https://primary.example.com/path", ":18448": externalURL, ":8088/path": "https://primary.example.com/path", ":18025": "https://proxy.example.com/18025/", ":18025/path": "https://proxy.example.com/18025/path"} {
		c = DdevBin + ` launch --print-url ` + target
		out, err = exec.RunHostCommand("bash", "-c", c)
		require.NoError(t, err, `couldn't run "%s", output=%s`, c, out)
		require.Equal(t, expect, strings.TrimRight(out, "\r\n"), "output of %s", c)
	}
	c = DdevBin + ` launch --print-url :3000`
	out, err = exec.RunHostCommand("bash", "-c", c)
	require.Error(t, err)
	require.Contains(t, out, "No external URL is configured for port 3000")

	// The "&" checks that the URL reaches qrencode as a single argument
	qrURL := "https://example.com/?a=1&b=2"
	for noColor, fixture := range map[string]string{"": "qrcode.txt", "1": "qrcode_no_color.txt"} {
		t.Setenv("NO_COLOR", noColor)
		expectedQRCode, err := os.ReadFile(filepath.Join(origDir, "testdata", t.Name(), fixture))
		require.NoError(t, err)
		c = DdevBin + ` launch --qr "` + qrURL + `"`
		out, err = exec.RunHostCommand("bash", "-c", c)
		require.NoError(t, err, `couldn't run "%s" with NO_COLOR=%s, output=%s`, c, noColor, out)
		require.Equal(t, qrURL+"\n"+strings.ReplaceAll(string(expectedQRCode), "\r\n", "\n"), strings.ReplaceAll(out, "\r\n", "\n"), "NO_COLOR=%s", noColor)
	}
}

// TestMysqlCommand tests `ddev mysql`
func TestMysqlCommand(t *testing.T) {
	assert := asrt.New(t)

	origDir, _ := os.Getwd()

	// Create a temporary directory and switch to it.
	tmpDir := testcommon.CreateTmpDir(t.Name())
	err := os.Chdir(tmpDir)
	require.NoError(t, err)

	app, err := ddevapp.NewApp(tmpDir, false)
	require.NoError(t, err)

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.Chdir(origDir)
		assert.NoError(err)
		err = os.RemoveAll(tmpDir)
		assert.NoError(err)
	})

	dbVersionsToTest := []ddevapp.DatabaseDesc{
		{Type: nodeps.MariaDB, Version: nodeps.MariaDBDefaultVersion},
	}
	if !testcommon.IsGotestShort(t) {
		dbVersionsToTest = append(dbVersionsToTest,
			ddevapp.DatabaseDesc{Type: nodeps.MySQL, Version: nodeps.MySQL80},
			ddevapp.DatabaseDesc{Type: nodeps.MySQL, Version: nodeps.MySQL84},
			ddevapp.DatabaseDesc{Type: nodeps.MySQL, Version: nodeps.MySQL97},
		)
	}

	for i, dbDesc := range dbVersionsToTest {
		desc := fmt.Sprintf("%s:%s", dbDesc.Type, dbDesc.Version)
		t.Logf("Testing ddev mysql with %s", desc)

		if i > 0 {
			err = app.Stop(true, false)
			require.NoError(t, err)
		}
		app.Database = dbDesc
		err = app.WriteConfig()
		require.NoError(t, err)
		err = app.Start()
		require.NoError(t, err, "app.Start() failed for %s", desc)

		// Test ddev mysql with explicit credentials
		command := osexec.Command("bash", "-c", "echo 'SHOW TABLES;' | "+DdevBin+" mysql --user=root --password=root --database=mysql")
		byteOut, err := command.CombinedOutput()
		require.NoError(t, err, "ddev mysql with explicit credentials failed for %s: %s", desc, string(byteOut))
		assert.Contains(string(byteOut), "columns_priv", "unexpected output for %s: %s", desc, string(byteOut))

		// Test ddev mysql without explicit credentials; relies on ~/.my.cnf being found via HOME.
		// This is a regression test for https://github.com/ddev/ddev/issues/8529 where
		// HOME="" on Podman/macOS prevented mysql from reading ~/.my.cnf.
		command = osexec.Command("bash", "-c", "echo 'SELECT 1;' | "+DdevBin+" mysql")
		byteOut, err = command.CombinedOutput()
		require.NoError(t, err, "ddev mysql without credentials failed for %s: %s", desc, string(byteOut))
	}
}

// TestPsqlCommand tests `ddev psql"
func TestPsqlCommand(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	assert := asrt.New(t)

	origDir, _ := os.Getwd()

	// Create a temporary directory and switch to it.
	tmpDir := testcommon.CreateTmpDir(t.Name())
	err := os.Chdir(tmpDir)
	require.NoError(t, err)

	app, err := ddevapp.NewApp(tmpDir, false)
	require.NoError(t, err)
	app.Database = ddevapp.DatabaseDesc{Type: nodeps.Postgres, Version: nodeps.PostgresDefaultVersion}
	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.Chdir(origDir)
		assert.NoError(err)
		_ = os.RemoveAll(tmpDir)
	})

	err = app.WriteConfig()
	require.NoError(t, err)

	err = app.Start()
	require.NoError(t, err)

	// Test ddev psql with \l
	out, err := exec.RunHostCommand("bash", "-c", fmt.Sprintf(`echo '\l' | %s psql -t`, DdevBin))
	assert.NoError(err, "out=%s", out)
	assert.Contains(out, `db        | db    | UTF8`)
}

// TestNpmNpxYarnCommands tests that the `ddev npm`, npx, and yarn commands behaves and install
// run in expected relative directory.
func TestNpmNpxYarnCommands(t *testing.T) {
	assert := asrt.New(t)

	origDir, _ := os.Getwd()

	site := TestSites[0]

	packageJSON := `
	{
	  "name": "junk",
	  "version": "1.0.0",
	  "description": "",
	  "main": "index.js",
	  "devDependencies": {},
	  "scripts": {
		"test": "echo \"Error: no test specified\" && exit 1"
	  },
	  "author": "",
	  "license": "ISC"
	}
	`

	app, err := ddevapp.NewApp(site.Dir, false)
	require.NoError(t, err)

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.Chdir(origDir)
		assert.NoError(err)
		_ = os.RemoveAll(filepath.Join(app.AppRoot, "one"))
		_ = os.RemoveAll(filepath.Join(app.AppRoot, "package.json"))
		_ = os.RemoveAll(filepath.Join(app.AppRoot, "package-lock.json"))
	})

	err = app.Start()
	require.NoError(t, err)

	testDirs := []string{"", "one", "one/two"}
	for _, d := range testDirs {
		workDir := filepath.Join(app.AppRoot, d)
		err = os.MkdirAll(workDir, 0755)
		require.NoError(t, err)
		err = os.Chdir(workDir)
		require.NoError(t, err)
		packageJSONFile := filepath.Join(workDir, "package.json")
		err = os.WriteFile(packageJSONFile, []byte(packageJSON), 0755)
		require.NoError(t, err)
		err = app.MutagenSyncFlush()
		require.NoError(t, err)
		out, err := exec.RunHostCommand(DdevBin, "npm", "install", "--no-audit")
		assert.NoError(err)
		assert.Contains(out, "up to date in", "d='%s', npm install has wrong output; output='%s'", d, out)
		out, err = exec.RunHostCommand(DdevBin, "npx", "-c", "echo hello")
		assert.NoError(err)
		assert.Contains(out, "hello", "d='%s', npx -c 'echo hello' has wrong output; output='%s'", d, out)
		out, err = exec.RunHostCommand(DdevBin, "yarn", "install")
		assert.NoError(err)
		assert.Contains(out, "success Saved lockfile")

		err = os.RemoveAll(packageJSONFile)
		assert.NoError(err)
		err = os.RemoveAll(filepath.Join(workDir, "package-lock.json"))
		assert.NoError(err)
		err = app.MutagenSyncFlush()
		require.NoError(t, err)
	}
}
