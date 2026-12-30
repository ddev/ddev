package ddevapp_test

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/docker"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/testcommon"
	"github.com/ddev/ddev/pkg/util"
	"github.com/ddev/ddev/pkg/versionconstants"
	"github.com/moby/moby/api/types/container"
	copy2 "github.com/otiai10/copy"
	asrt "github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// isSemver returns true if a string is a semantic version.
func isSemver(s string) bool {
	_, err := semver.NewVersion(s)
	return err == nil
}

// TestValidateDocroot verifies that ValidateDocroot rejects paths that escape the project root.
func TestValidateDocroot(t *testing.T) {
	assert := asrt.New(t)

	valid := []string{"", ".", "docroot", "web", "public/web", "web/../public"}
	for _, docroot := range valid {
		assert.NoError(ddevapp.ValidateDocroot(docroot), "expected docroot %q to be valid", docroot)
	}

	invalid := []string{"..", "../foo", "web/../..", "web/../../etc", string(filepath.Separator) + "etc/passwd"}
	for _, docroot := range invalid {
		assert.Error(ddevapp.ValidateDocroot(docroot), "expected docroot %q to be rejected", docroot)
	}
}

// TestValidateNodeJSRoot verifies that ValidateNodeJSRoot rejects paths that escape the project root.
func TestValidateNodeJSRoot(t *testing.T) {
	valid := []string{"", ".", "frontend", "web/themes/custom/mytheme", "web/../frontend"}
	for _, nodeJSRoot := range valid {
		require.NoError(t, ddevapp.ValidateNodeJSRoot(nodeJSRoot), "expected nodejs_root %q to be valid", nodeJSRoot)
	}

	invalid := []string{"..", "../foo", "web/../..", "web/../../etc", string(filepath.Separator) + "etc/passwd"}
	for _, nodeJSRoot := range invalid {
		require.Error(t, ddevapp.ValidateNodeJSRoot(nodeJSRoot), "expected nodejs_root %q to be rejected", nodeJSRoot)
	}
}

// TestValidateNodeJSRootAndVersion verifies that nodejs_root requires nodejs_version
// auto or engine, and that those two require a version file to read.
func TestValidateNodeJSRootAndVersion(t *testing.T) {
	appRoot := t.TempDir()
	nodeJSRootDir := filepath.Join(appRoot, "frontend")
	require.NoError(t, os.MkdirAll(nodeJSRootDir, 0755))

	require.Error(t, ddevapp.ValidateNodeJSRootAndVersion(appRoot, "frontend", "auto"), "expected an empty nodejs_root directory to be rejected")

	require.NoError(t, os.WriteFile(filepath.Join(nodeJSRootDir, ".nvmrc"), []byte("20\n"), 0644))
	require.NoError(t, ddevapp.ValidateNodeJSRootAndVersion(appRoot, "frontend", "auto"))

	// engine reads only engines.node, so .nvmrc alone does not satisfy it.
	require.Error(t, ddevapp.ValidateNodeJSRootAndVersion(appRoot, "frontend", "engine"))
	require.NoError(t, os.WriteFile(filepath.Join(nodeJSRootDir, "package.json"), []byte(`{"engines":{"node":"20"}}`), 0644))
	require.NoError(t, ddevapp.ValidateNodeJSRootAndVersion(appRoot, "frontend", "engine"))

	require.Error(t, ddevapp.ValidateNodeJSRootAndVersion(appRoot, "missing", "auto"), "expected a nonexistent nodejs_root directory to be rejected")

	// A project root with no version file cannot satisfy auto or engine either.
	for _, nodeJSVersion := range []string{"auto", "engine"} {
		require.Error(t, ddevapp.ValidateNodeJSRootAndVersion(appRoot, "", nodeJSVersion), "expected nodejs_version %q with no version file to be rejected", nodeJSVersion)
	}

	// Versions that read no version file need none, but they rule out nodejs_root.
	for _, nodeJSVersion := range []string{"", nodeps.NodeJSDefault, "16.0.0"} {
		require.NoError(t, ddevapp.ValidateNodeJSRootAndVersion(appRoot, "", nodeJSVersion), "expected nodejs_version %q to need no version file", nodeJSVersion)
		require.Error(t, ddevapp.ValidateNodeJSRootAndVersion(appRoot, "frontend", nodeJSVersion), "expected nodejs_root with nodejs_version %q to be rejected", nodeJSVersion)
	}
}

// TestLoadConfigYamlFile verifies that LoadConfigYamlFile correctly loads config and overrides.
func TestLoadConfigYamlFile(t *testing.T) {
	assert := asrt.New(t)
	testDir := testcommon.CreateTmpDir(t.Name())
	origDir, _ := os.Getwd()

	err := os.Chdir(testDir)
	assert.NoError(err)

	t.Cleanup(func() {
		err = os.Chdir(origDir)
		assert.NoError(err)
		_ = os.RemoveAll(testDir)
	})

	// Create a main config.yaml within .ddev directory
	ddevDir := filepath.Join(testDir, ".ddev")
	err = os.MkdirAll(ddevDir, 0755)
	assert.NoError(err)

	mainConfig := `name: mainproject
type: drupal10
php_version: "8.1"
web_environment:
  - MAIN_VAR=main
`
	err = os.WriteFile(filepath.Join(ddevDir, "config.yaml"), []byte(mainConfig), 0644)
	assert.NoError(err)

	// Create an override config.mac.yaml
	overrideConfig := `php_version: "8.2"
web_environment:
  - OVERRIDE_VAR=override
`
	err = os.WriteFile(filepath.Join(ddevDir, "config.mac.yaml"), []byte(overrideConfig), 0644)
	assert.NoError(err)

	// We don't need to manually construct app, Init() will do it.
	// But we need a dummy app to call Init() on if we want to follow that pattern,
	// or just call NewApp. Init() is method on DdevApp.
	app := &ddevapp.DdevApp{}

	// Helper to init the app structure
	err = app.Init(testDir)
	assert.NoError(err)

	// We MUST manually load config if we want to test LoadConfigYamlFile specifically,
	// BUT Init() -> NewApp() -> ReadConfig() should have ALREADY loaded it if ReadConfig works!
	// However, LoadConfigYamlFile is specifically for overrides or reloading.
	// Let's verify LoadConfigYamlFile works even if Init loaded it (it should reload/override).
	// Also app.ConfigPath is set by Init to .ddev/config.yaml

	err = app.LoadConfigYamlFile(app.ConfigPath)
	assert.NoError(err)

	assert.Equal("mainproject", app.Name)
	assert.Equal(nodeps.AppTypeDrupal10, app.Type)
	// Check single-file behavior (php_version should STILL be 8.1 because LoadConfigYamlFile doesn't load overrides)
	assert.Equal("8.1", app.PHPVersion)

	// Now check that ReadConfig(true) DOES load the override
	_, err = app.ReadConfig(true)
	assert.NoError(err)
	assert.Equal("8.2", app.PHPVersion)
}

// TestNewConfig tests functionality around creating a new config, writing it to disk, and reading the resulting config.
func TestNewConfig(t *testing.T) {
	assert := asrt.New(t)
	// Create a temporary directory and change to it for the duration of this test.
	testDir := testcommon.CreateTmpDir(t.Name())

	origDir, _ := os.Getwd()

	// Load a new Config
	app, err := ddevapp.NewApp(testDir, true)
	assert.NoError(err)

	t.Cleanup(func() {
		err = os.Chdir(origDir)
		assert.NoError(err)
		err = app.Stop(true, false)
		assert.NoError(err)
		_ = os.RemoveAll(testDir)
	})

	// Ensure the config uses specified defaults.
	assert.Equal(app.GetDBImage(), docker.GetDBImage(nodeps.MariaDB, ""))
	assert.Equal(app.WebImage, docker.GetWebImage())
	app.Name = util.RandString(32)
	app.Type = nodeps.AppTypeDrupal8

	// WriteConfig the app.
	err = app.WriteConfig()
	assert.NoError(err)
	_, err = os.Stat(app.ConfigPath)
	assert.NoError(err)

	loadedConfig, err := ddevapp.NewApp(testDir, true)
	assert.NoError(err)
	assert.Equal(app.Name, loadedConfig.Name)
	assert.Equal(app.Type, loadedConfig.Type)
}

// TestConfigHasAllowedLocation tests to ensure that a new project
// cannot be configured in the home directory, its parent directories,
// or the global config directory, but allows reconfiguration in a subdirectory.
func TestConfigHasAllowedLocation(t *testing.T) {
	assert := asrt.New(t)

	origDir, _ := os.Getwd()

	// Make sure we're not allowed to config in home directory.
	tmpDir, _ := os.UserHomeDir()
	_, err := ddevapp.NewApp(tmpDir, false)
	require.Error(t, err, "'ddev config' must not be allowed in %s", tmpDir)
	require.Contains(t, err.Error(), "is not allowed in your home directory")

	// Make sure we're not allowed to config in the parent directory of the home directory.
	tmpDir = filepath.Dir(tmpDir)
	_, err = ddevapp.NewApp(tmpDir, false)
	require.Error(t, err, "'ddev config' must not be allowed in %s", tmpDir)
	require.Contains(t, err.Error(), "is not allowed in the parent directory of your home directory")

	// Make sure we're not allowed to config in global config directory.
	tmpDir = globalconfig.GetGlobalDdevDir()
	_, err = ddevapp.NewApp(tmpDir, false)
	require.Error(t, err, "'ddev config' must not be allowed in %s", tmpDir)
	require.Contains(t, err.Error(), "is not allowed in your global config directory")

	// Make sure we're not allowed to config in the root of ddev/ddev project itself.
	// origDir is "pkg/ddevapp", we need to go two levels up.
	tmpDir = filepath.Dir(filepath.Dir(origDir))
	_, err = ddevapp.NewApp(tmpDir, false)
	require.Error(t, err, "'ddev config' must not be allowed in %s", tmpDir)
	require.Contains(t, err.Error(), "cannot be created in the DDEV source code")

	_ = os.Chdir(origDir)

	// Create a temporary directory and change to it for the duration of this test.
	tmpDir = testcommon.CreateTmpDir(t.Name())

	// Load a new Config
	app, err := ddevapp.NewApp(tmpDir, false)
	assert.NoError(err)

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.Chdir(origDir)
		assert.NoError(err)
		_ = os.RemoveAll(tmpDir)
	})

	// WriteConfig the app.
	err = app.WriteConfig()
	assert.NoError(err)
	_, err = os.Stat(app.ConfigPath)
	assert.NoError(err)

	subdir := filepath.Join(app.AppRoot, "subdir")
	err = os.Mkdir(subdir, 0777)
	assert.NoError(err)
	err = os.Chdir(subdir)
	assert.NoError(err)
	subdirApp, err := ddevapp.NewApp(subdir, false)
	assert.NoError(err)
	_ = subdirApp

	// Make sure we're not allowed to config in any project parent directory
	// Checking the project parent directory here
	_, err = ddevapp.NewApp(filepath.Dir(tmpDir), false)
	require.Error(t, err, "'ddev config' must not be allowed in %s", filepath.Dir(tmpDir))
	require.Contains(t, err.Error(), "is not allowed")
	require.Contains(t, err.Error(), "because another project exists in the subdirectory")

	// Make sure we're not allowed to config in any project parent directory
	// Checking parent directory of the project parent directory here
	_, err = ddevapp.NewApp(filepath.Dir(filepath.Dir(tmpDir)), false)
	require.Error(t, err, "'ddev config' must not be allowed in %s", filepath.Dir(filepath.Dir(tmpDir)))
	require.Contains(t, err.Error(), "is not allowed")
	require.Contains(t, err.Error(), "because another project exists in the subdirectory")
}

// TestAllowedAppType tests the IsValidAppType function.
func TestAllowedAppTypes(t *testing.T) {
	assert := asrt.New(t)
	for _, v := range ddevapp.GetValidAppTypes() {
		assert.True(ddevapp.IsValidAppType(v))
	}

	for i := 1; i <= 50; i++ {
		randomType := util.RandString(32)
		assert.False(ddevapp.IsValidAppType(randomType))
	}
}

// TestPrepDirectory ensures the configuration directory can be created with the correct permissions.
func TestPrepDirectory(t *testing.T) {
	assert := asrt.New(t)
	origDir, _ := os.Getwd()
	// Create a temporary directory and change to it for the duration of this test.
	testDir := testcommon.CreateTmpDir("TestPrepDirectory")
	err := os.Chdir(testDir)
	require.NoError(t, err)

	t.Cleanup(func() {
		err = os.Chdir(origDir)
		assert.NoError(err)
		_ = os.RemoveAll(testDir)
	})
	app, err := ddevapp.NewApp(testDir, true)
	assert.NoError(err)

	// Prep the directory.
	err = ddevapp.PrepDdevDirectory(app)
	assert.NoError(err)

	// Read directory info an ensure it exists.
	_, err = os.Stat(filepath.Dir(app.ConfigPath))
	assert.NoError(err)
}

// TestHostName tests that the TestSite.Hostname() field returns the hostname as expected.
func TestHostName(t *testing.T) {
	assert := asrt.New(t)
	origDir, _ := os.Getwd()
	testDir := testcommon.CreateTmpDir("TestHostName")
	err := os.Chdir(testDir)
	require.NoError(t, err)
	app, err := ddevapp.NewApp(testDir, true)
	assert.NoError(err)
	t.Cleanup(func() {
		err = os.Chdir(origDir)
		assert.NoError(err)
		err = app.Stop(true, false)
		assert.NoError(err)
		_ = os.RemoveAll(testDir)
	})
	app.Name = util.RandString(32)

	assert.Equal(app.GetHostname(), strings.ToLower(app.Name+"."+app.ProjectTLD))
}

// TestWriteDockerComposeYaml tests the writing of a .ddev/docker-compose-* file.
func TestWriteDockerComposeYaml(t *testing.T) {
	// Set up tests and give ourselves a working directory.
	assert := asrt.New(t)
	origDir, _ := os.Getwd()
	testDir := testcommon.CreateTmpDir(t.Name())

	app, err := ddevapp.NewApp(testDir, true)
	assert.NoError(err)

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.Chdir(origDir)
		assert.NoError(err)
		_ = os.RemoveAll(testDir)
	})

	app.Name = util.RandString(32)
	app.Type = ddevapp.GetValidAppTypes()[0]

	// WriteConfig a config to create/prep necessary directories.
	err = app.WriteConfig()
	assert.NoError(err)

	t.Setenv("CI", "ci-from-host")
	// After the config has been written and directories exist, the write should work.
	_ = app.DockerEnv()
	err = app.WriteDockerComposeYAML()
	assert.NoError(err)

	// Ensure we can read from the base file and that it's a regular file with the expected name.
	fileinfo, err := os.Stat(app.DockerComposeYAMLPath())
	assert.NoError(err)
	assert.False(fileinfo.IsDir())
	assert.Equal(".ddev-docker-compose-base.yaml", fileinfo.Name())

	composeBytes, err := os.ReadFile(app.DockerComposeYAMLPath())
	assert.NoError(err)
	contentString := string(composeBytes)
	assert.Contains(contentString, "ddev_default")
	assert.Contains(contentString, "IS_DDEV_PROJECT")

	// Ensure we can read from the full file and that it's a regular file with the expected name.
	fileinfo, err = os.Stat(app.DockerComposeFullRenderedYAMLPath())
	assert.NoError(err)
	assert.False(fileinfo.IsDir())
	assert.Equal(".ddev-docker-compose-full.yaml", fileinfo.Name())

	composeBytes, err = os.ReadFile(app.DockerComposeFullRenderedYAMLPath())
	assert.NoError(err)
	contentString = string(composeBytes)
	assert.Contains(contentString, app.GetComposeProjectName())
	assert.Contains(contentString, app.Type)
	assert.Contains(contentString, "CI: ci-from-host")
}

// TestPHPIDEConfigLowercase verifies that PHP_IDE_CONFIG uses a lowercase project name,
// ensuring PhpStorm server name matching works for projects with uppercase names.
// See https://github.com/ddev/ddev/issues/8225.
func TestPHPIDEConfigLowercase(t *testing.T) {
	assert := asrt.New(t)
	origDir, _ := os.Getwd()
	testDir := testcommon.CreateTmpDir(t.Name())

	app, err := ddevapp.NewApp(testDir, true)
	require.NoError(t, err)

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.Chdir(origDir)
		assert.NoError(err)
		_ = os.RemoveAll(testDir)
	})

	app.Name = "ISSUE-123"
	app.Type = ddevapp.GetValidAppTypes()[0]

	err = app.WriteConfig()
	require.NoError(t, err)
	_ = app.DockerEnv()
	err = app.WriteDockerComposeYAML()
	require.NoError(t, err)

	composeBytes, err := os.ReadFile(app.DockerComposeYAMLPath())
	require.NoError(t, err)
	contentString := string(composeBytes)

	// PHP_IDE_CONFIG serverName must be lowercase to match the server name nginx sends,
	// so PhpStorm can match CLI and web-request debugging sessions to the same server.
	assert.Contains(contentString, "PHP_IDE_CONFIG=serverName=issue-123.")
	assert.NotContains(contentString, "PHP_IDE_CONFIG=serverName=ISSUE-123.")
}

// TestConfigCommand tests the interactive config options.
func TestConfigCommand(t *testing.T) {
	// Set up tests and give ourselves a working directory.
	assert := asrt.New(t)
	origDir, _ := os.Getwd()

	const apptypePos = 0
	const phpVersionPos = 1
	testMatrix := map[string][]string{
		"magentophpversion":  {nodeps.AppTypeMagento, nodeps.PHPDefault},
		"mahophpversion":     {nodeps.AppTypeMaho, nodeps.PHPDefault},
		"drupal7phpversion":  {nodeps.AppTypeDrupal7, nodeps.PHP82},
		"Drupal11phpversion": {nodeps.AppTypeDrupal11, nodeps.PHPDefault},
	}

	for testName, testValues := range testMatrix {
		testDir := testcommon.CreateTmpDir(t.Name() + "_" + testName)
		// "magento" is followed by a Magento version question.
		typeAnswer := testValues[apptypePos]
		if typeAnswer == nodeps.AppTypeMagento {
			typeAnswer += "\n1"
		}

		// Create a docroot folder.
		err := os.Mkdir(filepath.Join(testDir, "docroot"), 0644)
		if err != nil {
			t.Errorf("Could not create docroot directory under %s", testDir)
		}

		// Create the ddevapp we'll use for testing.
		// This will not return an error, since there is no existing configuration.
		app, err := ddevapp.NewApp(testDir, true)
		assert.NoError(err)

		t.Cleanup(func() {
			err = app.Stop(true, false)
			assert.NoError(err)
			err = os.Chdir(origDir)
			assert.NoError(err)
			_ = os.RemoveAll(testDir)
		})
		// Randomize some values to use for Stdin during testing.
		name := strings.ToLower(util.RandString(16))
		invalidAppType := strings.ToLower(util.RandString(8))

		// Create an example input buffer that writes the sitename, a valid document root,
		// an invalid app type, and finally a valid app type (from test matrix)
		input := fmt.Sprintf("no\n%s\ndocroot\n%s\n%s", name, invalidAppType, typeAnswer)
		scanner := bufio.NewScanner(strings.NewReader(input))
		util.SetInputScanner(scanner)

		restoreOutput := util.CaptureUserOut()
		restoreStdout := util.CaptureStdOut()
		err = app.PromptForConfig()
		prompts := restoreStdout()
		out := restoreOutput()
		require.NoError(t, err, "output=%s\nprompts=%s", out, prompts)

		// Ensure we have expected vales in output.
		assert.Contains(out, testDir)
		assert.Contains(out, fmt.Sprintf("'%s' is not a valid project type", invalidAppType))

		// Create an example input buffer that writes an invalid projectname, then a valid-project-name,
		// a valid document root, a valid app type
		input = fmt.Sprintf("no\ninvalid_project_name\n%s\ndocroot\n%s", name, typeAnswer)
		scanner = bufio.NewScanner(strings.NewReader(input))
		util.SetInputScanner(scanner)

		restoreOutput = util.CaptureUserOut()
		restoreStdout = util.CaptureStdOut()
		err = app.PromptForConfig()
		prompts = restoreStdout()
		out = restoreOutput()
		assert.NoError(err, "output=%s\nprompts=%s", out, prompts)

		// Ensure we have expected vales in output.
		assert.Contains(out, testDir)
		assert.Contains(out, "invalid_project_name is not a valid project name")

		// Ensure values were properly set on the app struct.
		assert.Equal(name, app.Name)
		assert.Equal(testValues[apptypePos], app.Type)
		assert.Equal("docroot", app.Docroot)
		assert.EqualValues(testValues[phpVersionPos], app.PHPVersion, "PHP value incorrect for apptype %v (expected %s got %s) (%v)", app.Type, testValues[phpVersionPos], app.PHPVersion, app)
		err = ddevapp.PrepDdevDirectory(app)
		assert.NoError(err)
	}
}

// TestConfigCommandSuggested checks the configuration PromptForConfig offers,
// and that the PHP version, database, and webserver can be chosen instead.
func TestConfigCommandSuggested(t *testing.T) {
	origDir, _ := os.Getwd()
	testDir := testcommon.CreateTmpDir(t.Name())
	require.NoError(t, os.MkdirAll(filepath.Join(testDir, "web", "core"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(testDir, "web", "index.php"), nil, 0644))
	defaultName := ddevapp.NormalizeProjectName(filepath.Base(testDir))

	newApp := func() *ddevapp.DdevApp {
		app, err := ddevapp.NewApp(testDir, true)
		require.NoError(t, err)
		return app
	}
	t.Cleanup(func() {
		_ = newApp().Stop(true, false)
		_ = os.Chdir(origDir)
		_ = os.RemoveAll(testDir)
	})
	prompt := func(app *ddevapp.DdevApp, input string) string {
		util.SetInputScanner(bufio.NewScanner(strings.NewReader(input)))
		restoreOutput := util.CaptureUserOut()
		restoreStdout := util.CaptureStdOut()
		err := app.PromptForConfig()
		prompts := restoreStdout()
		out := restoreOutput()
		require.NoError(t, err, "output=%s\nprompts=%s", out, prompts)
		return out
	}

	t.Run("accepted", func(t *testing.T) {
		app := newApp()
		out := prompt(app, "\n")
		require.Contains(t, out, "DDEV suggests this configuration:")
		require.Contains(t, out, "Docroot:   web")
		require.Equal(t, defaultName, app.Name)
		require.Equal(t, "web", app.Docroot)
		require.Equal(t, nodeps.AppTypePHP, app.Type)
		require.Equal(t, nodeps.PHPDefault, app.PHPVersion)
		require.Equal(t, ddevapp.DatabaseDefault, app.Database)
	})

	t.Run("defaults", func(t *testing.T) {
		app := newApp()
		_ = prompt(app, "no\n")
		require.Equal(t, defaultName, app.Name)
		require.Equal(t, "web", app.Docroot)
		require.Equal(t, nodeps.AppTypePHP, app.Type)
		require.Equal(t, nodeps.PHPDefault, app.PHPVersion)
		require.Equal(t, ddevapp.DatabaseDefault, app.Database)
		require.Equal(t, nodeps.WebserverDefault, app.WebserverType)
	})

	t.Run("customized", func(t *testing.T) {
		app := newApp()
		// Each invalid answer is asked again; the empty one takes MySQL's default version.
		input := strings.Join([]string{
			"no", "customized", "", "drupal7",
			"9.9", nodeps.PHP83,
			"oracle", nodeps.MySQL, "11.8", "",
			nodeps.WebserverApacheFPM,
		}, "\n")
		out := prompt(app, input)
		require.Contains(t, out, "'9.9' is not a valid PHP version")
		require.Contains(t, out, "'oracle' is not a valid database type")
		require.Contains(t, out, "'11.8' is not a valid MySQL version")
		require.Equal(t, "customized", app.Name)
		require.Equal(t, nodeps.AppTypeDrupal7, app.Type)
		require.Equal(t, nodeps.PHP83, app.PHPVersion)
		require.Equal(t, ddevapp.DatabaseDesc{Type: nodeps.MySQL, Version: nodeps.MySQL84}, app.Database)
		require.Equal(t, nodeps.WebserverApacheFPM, app.WebserverType)
	})

	t.Run("drupal version", func(t *testing.T) {
		app := newApp()
		// After "drupal" comes its version; an empty answer means the latest stable.
		_ = prompt(app, "no\n\n\ndrupal\n\n")
		require.Equal(t, nodeps.AppTypeDrupalLatestStable, app.Type)

		app = newApp()
		out := prompt(app, "no\n\n\ndrupal\n13\n7\n")
		require.Contains(t, out, "'13' is not a valid project version")
		require.Equal(t, nodeps.AppTypeDrupal7, app.Type)
		require.Equal(t, nodeps.PHP82, app.PHPVersion)
	})

	t.Run("magento and bedrock", func(t *testing.T) {
		app := newApp()
		// An empty answer after "magento" means Magento 2.
		_ = prompt(app, "no\n\n\nmagento\n\n")
		require.Equal(t, nodeps.AppTypeMagento2, app.Type)

		app = newApp()
		_ = prompt(app, "no\n\n\nmagento\n1\n")
		require.Equal(t, nodeps.AppTypeMagento, app.Type)

		// Bedrock is its own type, with no second question.
		app = newApp()
		_ = prompt(app, "no\n\n\nwp-bedrock\n")
		require.Equal(t, nodeps.AppTypeWPBedrock, app.Type)
	})

	t.Run("project type families", func(t *testing.T) {
		families := ddevapp.ProjectTypeFamilies()
		for _, family := range []string{nodeps.AppTypeDrupal, nodeps.AppTypeMagento, nodeps.AppTypeWordPress, nodeps.AppTypeWPBedrock, nodeps.AppTypeMaho, nodeps.AppTypeBackdrop} {
			require.Contains(t, families, family)
		}
		for _, member := range []string{nodeps.AppTypeDrupal11, nodeps.AppTypeMagento2} {
			require.NotContains(t, families, member)
		}

		versions, fallback := ddevapp.ProjectTypeVersions(nodeps.AppTypeDrupal)
		require.Equal(t, []string{"6", "7", "8", "9", "10", "11", "12"}, versions)
		require.Equal(t, nodeps.DefaultDrupalSettingsVersion, fallback)
		versions, fallback = ddevapp.ProjectTypeVersions(nodeps.AppTypeMagento)
		require.Equal(t, []string{"1", "2"}, versions)
		require.Equal(t, "2", fallback)
		versions, _ = ddevapp.ProjectTypeVersions(nodeps.AppTypeMaho)
		require.Nil(t, versions)

		for appType, want := range map[string][2]string{
			nodeps.AppTypeDrupal10:  {nodeps.AppTypeDrupal, "10"},
			nodeps.AppTypeMagento:   {nodeps.AppTypeMagento, "1"},
			nodeps.AppTypeMagento2:  {nodeps.AppTypeMagento, "2"},
			nodeps.AppTypeWordPress: {nodeps.AppTypeWordPress, ""},
			nodeps.AppTypeWPBedrock: {nodeps.AppTypeWPBedrock, ""},
			nodeps.AppTypeMaho:      {nodeps.AppTypeMaho, ""},
		} {
			family, option := ddevapp.SplitProjectType(appType)
			require.Equal(t, want, [2]string{family, option}, appType)
			require.Equal(t, appType, ddevapp.JoinProjectType(family, option))
		}
		require.Equal(t, "1 / OpenMage", ddevapp.ProjectTypeOptionDisplay(nodeps.AppTypeMagento, "1"))
	})

	t.Run("configured type", func(t *testing.T) {
		app := newApp()
		app.Type = nodeps.AppTypeDrupal11
		require.Equal(t, nodeps.AppTypeDrupal11, app.SuggestedConfigChoices().Type)
	})

	t.Run("applied choices", func(t *testing.T) {
		app := newApp()
		choices := app.ConfigTypeDefaults(ddevapp.ConfigChoices{Name: "applied", Docroot: "web", Type: nodeps.AppTypeDrupal7})
		require.Equal(t, nodeps.PHP82, choices.PHPVersion)
		choices.Database = ddevapp.DatabaseDesc{Type: nodeps.Postgres, Version: nodeps.Postgres17}
		require.NoError(t, app.ApplyConfigChoices(choices))
		require.Equal(t, choices, ddevapp.ConfigChoices{Name: app.Name, Docroot: app.Docroot, Type: app.Type, PHPVersion: app.PHPVersion, Database: app.Database, WebserverType: app.WebserverType})

		choices.Name = "not_valid"
		require.ErrorContains(t, newApp().ApplyConfigChoices(choices), "not a valid project name")
	})

	t.Run("kept database version", func(t *testing.T) {
		app := newApp()
		app.Database = ddevapp.DatabaseDesc{Type: nodeps.Postgres, Version: nodeps.Postgres17}
		_ = prompt(app, "no\n")
		require.Equal(t, ddevapp.DatabaseDesc{Type: nodeps.Postgres, Version: nodeps.Postgres17}, app.Database)
	})
}

// TestConfigCommandProjectNormalization tests behavior when normalizing project names.
// For example, a directory like "some_dir" should result in project name "some-dir"
func TestConfigCommandProjectNormalization(t *testing.T) {
	assert := asrt.New(t)
	origDir, _ := os.Getwd()

	testMatrix := []struct {
		name        string
		expectation string
	}{
		{"normalname", "normalname"},
		{"with-hyphen", "with-hyphen"},
		{"with_underscore", "with-underscore"},
		{"with.dot", "with.dot"},
	}

	for _, tc := range testMatrix {
		t.Run(tc.name, func(t *testing.T) {
			baseTestDir := t.TempDir()
			testDir := filepath.Join(baseTestDir, tc.name)
			err := os.Mkdir(testDir, 0755)
			require.NoError(t, err)

			// Create the app we'll use for testing.
			app, err := ddevapp.NewApp(testDir, false)
			require.NoError(t, err)

			require.Equal(t, tc.expectation, app.Name)

			t.Cleanup(func() {
				_ = app.Stop(true, false)
				_ = os.Chdir(origDir)
			})

			err = ddevapp.PrepDdevDirectory(app)
			assert.NoError(err)
		})
	}
}

// TestConfigCommandDocrootDetection asserts the default docroot is detected.
func TestConfigCommandDocrootDetection(t *testing.T) {
	// Set up tests and give ourselves a working directory.
	assert := asrt.New(t)
	origDir, _ := os.Getwd()

	testMatrix := ddevapp.AvailablePHPDocrootLocations()
	for index, testDocrootName := range testMatrix {
		tmpDir := testcommon.CreateTmpDir(fmt.Sprintf("TestConfigCommand_%v", index))

		// Create a document root folder.
		err := os.MkdirAll(filepath.Join(tmpDir, filepath.Join(testDocrootName)), 0755)
		if err != nil {
			t.Errorf("Could not create %s directory under %s", testDocrootName, tmpDir)
		}
		_, err = os.OpenFile(filepath.Join(tmpDir, filepath.Join(testDocrootName), "index.php"), os.O_RDONLY|os.O_CREATE, 0664)
		assert.NoError(err)

		// Create the ddevapp we'll use for testing.
		// This will not return an error, since there is no existing configuration.
		app, err := ddevapp.NewApp(tmpDir, true)
		assert.NoError(err)

		t.Cleanup(func() {
			err = os.Chdir(origDir)
			assert.NoError(err)
			err = app.Stop(true, false)
			assert.NoError(err)
			_ = os.RemoveAll(tmpDir)
		})
		// Randomize some values to use for Stdin during testing.
		name := strings.ToLower(util.RandString(16))

		// Create an example input buffer that writes the site name, accepts the
		// default document root and provides a valid app type.
		input := fmt.Sprintf("no\n%s\n\ndrupal8", name)
		scanner := bufio.NewScanner(strings.NewReader(input))
		util.SetInputScanner(scanner)

		restoreOutput := util.CaptureStdOut()
		err = app.PromptForConfig()
		assert.NoError(err, t)
		out := restoreOutput()

		assert.Contains(out, fmt.Sprintf("Docroot Location (%s)", testDocrootName))

		// Ensure values were properly set on the app struct.
		assert.Equal(name, app.Name)
		assert.Equal(nodeps.AppTypeDrupal8, app.Type)
		assert.Equal(testDocrootName, app.Docroot)
		err = ddevapp.PrepDdevDirectory(app)
		assert.NoError(err)
	}
}

// TestConfigCommandDocrootDetection asserts the default docroot is detected and has index.php.
// The `web` docroot check is before `docroot` this verifies the directory with an
// existing index.php is selected.
func TestConfigCommandDocrootDetectionIndexVerification(t *testing.T) {
	// Set up tests and give ourselves a working directory.
	assert := asrt.New(t)

	origDir, _ := os.Getwd()
	testDir := testcommon.CreateTmpDir("TestConfigCommand_testDocrootIndex")

	// Create a document root folder.
	err := os.MkdirAll(filepath.Join(testDir, filepath.Join("web")), 0755)
	if err != nil {
		t.Errorf("Could not create %s directory under %s", "web", testDir)
	}
	err = os.MkdirAll(filepath.Join(testDir, filepath.Join("docroot")), 0755)
	if err != nil {
		t.Errorf("Could not create %s directory under %s", "docroot", testDir)
	}
	_, err = os.OpenFile(filepath.Join(testDir, "docroot", "index.php"), os.O_RDONLY|os.O_CREATE, 0664)
	assert.NoError(err)

	// Create the ddevapp we'll use for testing.
	// This will not return an error, since there is no existing configuration.
	app, err := ddevapp.NewApp(testDir, true)
	assert.NoError(err)

	t.Cleanup(func() {
		err = os.Chdir(origDir)
		assert.NoError(err)
		err = app.Stop(true, false)
		assert.NoError(err)
		_ = os.RemoveAll(testDir)
	})
	// Randomize some values to use for Stdin during testing.
	name := strings.ToLower(util.RandString(16))

	// Create an example input buffer that writes the site name, accepts the
	// default document root and provides a valid app type.
	input := fmt.Sprintf("no\n%s\n\ndrupal8", name)
	scanner := bufio.NewScanner(strings.NewReader(input))
	util.SetInputScanner(scanner)

	restoreOutput := util.CaptureStdOut()
	err = app.PromptForConfig()
	assert.NoError(err, t)
	out := restoreOutput()

	assert.Contains(out, fmt.Sprintf("Docroot Location (%s)", "docroot"))

	// Ensure values were properly set on the app struct.
	assert.Equal(name, app.Name)
	assert.Equal(nodeps.AppTypeDrupal8, app.Type)
	assert.Equal("docroot", app.Docroot)
	err = ddevapp.PrepDdevDirectory(app)
	assert.NoError(err)
}

// TestReadConfig tests reading config values from file and fallback to defaults for values not exposed.
func TestReadConfig(t *testing.T) {
	assert := asrt.New(t)

	// This closely resembles the values one would have from NewApp()
	app := &ddevapp.DdevApp{
		ConfigPath: filepath.Join("testdata", "config.yaml"),
		AppRoot:    "testdata",
		Name:       "TestRead",
	}

	_, err := app.ReadConfig(false)
	d, _ := os.Getwd()
	require.NoError(t, err, "Unable to c.ReadConfig() in %s, err: %v", d, err)

	// Values not defined in file, we should still have default values
	assert.Equal(app.Name, "TestRead")

	// Values defined in file, we should have values from file
	assert.Equal(app.Type, nodeps.AppTypeDrupal8)
	assert.Equal(app.Docroot, "test")
	assert.Equal(app.WebImage, "test/testimage:latest")
	assert.Equal(app.DBImage, "test/testdbimage:latest")
}

// TestReadConfigCRLF tests reading config values from a file with Windows
// CRLF line endings in it.
func TestReadConfigCRLF(t *testing.T) {
	assert := asrt.New(t)

	// This closely resembles the values one would have from NewApp()
	app := &ddevapp.DdevApp{
		ConfigPath: filepath.Join("testdata", t.Name(), ".ddev", "config.yaml"),
		AppRoot:    filepath.Join("testdata", t.Name()),
		Name:       t.Name(),
	}

	_, err := app.ReadConfig(false)
	if err != nil {
		t.Fatalf("Unable to c.ReadConfig(), err: %v", err)
	}

	// Values not defined in file, we should still have default values
	assert.Equal(app.Name, t.Name())

	// Values defined in file, we should have values from file
	assert.Equal(app.Docroot, "public")
}

// TestConfigValidate tests validation of configuration values.
func TestConfigValidate(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	if nodeps.IsEnvFalse("DDEV_RUN_TEST_ANYWAY") && (nodeps.IsMacOS() || nodeps.IsWindows()) {
		t.Skip("Skipping on macOS/Windows")
	}

	site := TestSites[0]
	app, err := ddevapp.NewApp(site.Dir, false)
	require.NoError(t, err)
	savedApp := *app

	t.Cleanup(func() {
		err = app.Stop(true, false)
		require.NoError(t, err)
		app = &savedApp
		err = app.WriteConfig()
		require.NoError(t, err)
	})

	appName := app.Name
	appType := app.Type
	ddevVersion := versionconstants.DdevVersion

	err = app.ValidateConfig()
	if err != nil {
		t.Fatalf("Failed to app.ValidateConfig(), err=%v", err)
	}

	testCases := []struct {
		description       string
		ddevVersion       string
		versionConstraint string
		error             string
	}{
		{"Invalid constraint", ddevVersion, ">= 1.twentythree", "constraint is not valid"},
		{"Lower version", "v1.22.0", ">= 1.23", "your DDEV version 'v1.22.0' doesn't meet the constraint '>= 1.23'"},
		{"Equal version", "v1.23.0", ">= 1.23", ""},
		{"Not semver version", "2134asdf-dirty", ">= 1.23", ""},
		{"Lower semver version with suffix (>=)", "v1.22.3-11-g8baef014e", ">= 1.23", "your DDEV version 'v1.22.3-11-g8baef014e' doesn't meet the constraint '>= 1.23'"},
		{"Lower semver version with suffix (>)", "v1.22.3-11-g8baef014e", "> 1.23", "your DDEV version 'v1.22.3-11-g8baef014e' doesn't meet the constraint '> 1.23'"},
		{"Equal semver version with suffix (>=)", "v1.22.3-11-g8baef014e", ">= 1.22", ""},
		{"Equal semver version with suffix (>)", "v1.22.3-11-g8baef014e", "> 1.22", "your DDEV version 'v1.22.3-11-g8baef014e' doesn't meet the constraint '> 1.22'"},
		{"Constraint with suffix", "v1.22.3-11-g8baef014e", ">= 1.23.0-0", "your DDEV version 'v1.22.3-11-g8baef014e' doesn't meet the constraint '>= 1.23.0-0'"},
		{"Lower prerelease version", "v1.22.3-alpha2", ">= v1.22.3-alpha3", "your DDEV version 'v1.22.3-alpha2' doesn't meet the constraint '>= v1.22.3-alpha3'"},
		{"Greater prerelease version", "v1.22.3-beta1", ">= v1.22.3-alpha3", ""},
		{"Compare with suffixes", "v1.22.3-11-g8baef014e", ">= 1.22.0-0", ""},
		{"Greater", "v1.22.3", ">1.22.3", "your DDEV version 'v1.22.3' doesn't meet the constraint '>1.22.3'"},
		{"Greater prerelease", "v1.22.3-11-g8baef014e", ">1.22.3", ""},
		{"Greater than", "v1.22.3", ">=1.22.3", ""},
		{"Greater prerelease", "v1.22.3-11-g8baef014e", ">1.22.3", ""},
		{"Greater than prerelease", "v1.22.3-11-g8baef014e", ">=1.22.3", ""},
		{"Greater than prerelease with suffix (>)", "v1.22.3-11-g8baef014e", "> 1.22.3-10", ""},
		{"Greater than prerelease with suffix (>=)", "v1.22.3-11-g8baef014e", ">=1.22.3-11", ""},
		{"Greater than prerelease with suffix (<)", "v1.22.3-11-g8baef014e", "<1.22.3-12", ""},
		{"Greater than prerelease with suffix (<=)", "v1.22.3-11-g8baef014e", "<= 1.22.3-12", ""},
		{"Greater than prerelease with suffix fail", "v1.22.3-11-g8baef014e", ">=1.22.3-12", "your DDEV version 'v1.22.3-11-g8baef014e' doesn't meet the constraint '>=1.22.3-12'"},
		{"Extended condition", "v1.22.3", ">1.22.3 <1.22.4", "your DDEV version 'v1.22.3' doesn't meet the constraint '>1.22.3 <1.22.4'"},
		{"Extended condition equals", "v1.22.3", ">=1.22.3 <1.22.4", ""},
		{"Extended condition prerelease", "v1.22.3-11-g8baef014e", ">1.22.3, <1.22.4", ""},
		{"Extended condition equals prerelease", "v1.22.3-11-g8baef014e", ">=1.22.3 <1.22.4", ""},
		{"Extended condition OR", "v1.22.3", ">=1.22.3 <1.22.4 || 1.22.3", ""},
		{"Extended condition OR prerelease", "v1.22.3-11-g8baef014e", ">=1.22.3 <1.22.4 || 1.22.3", ""},
		{"Extended condition OR fail", "v1.22.3", "1.22.2 || 1.22.4", "your DDEV version 'v1.22.3' doesn't meet the constraint '1.22.2 || 1.22.4'"},
		{"Extended condition OR fail prerelease", "v1.22.3-11-g8baef014e", "1.22.2 || 1.22.4 || v1.22.3-11-g123", "your DDEV version 'v1.22.3-11-g8baef014e' doesn't meet the constraint '1.22.2 || 1.22.4 || v1.22.3-11-g123'"},
		{"Wildcard", "v1.22.3", "1.22.x", ""},
		{"Wildcard fail", "v1.22.3", "1.23.X", "your DDEV version 'v1.22.3' doesn't meet the constraint '1.23.X'"},
		{"Wildcard star", "v1.22.3", "*", ""},
		{"Wildcard prerelease", "v1.22.3-11-g8baef014e", "1.22.x", ""},
		{"Wildcard fail prerelease", "v1.22.3-11-g8baef014e", "1.23.X", "your DDEV version 'v1.22.3-11-g8baef014e' doesn't meet the constraint '1.23.X'"},
		{"Wildcard star prerelease", "v1.22.3-11-g8baef014e", "*", ""},
	}

	for _, tc := range testCases {
		t.Run(tc.description, func(t *testing.T) {
			versionconstants.DdevVersion = tc.ddevVersion
			app.DdevVersionConstraint = tc.versionConstraint
			err = app.ValidateConfig()
			if tc.error == "" {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.error)
			}
			app.DdevVersionConstraint = ""
			versionconstants.DdevVersion = ddevVersion
		})
	}

	app.Name = "Invalid!"
	err = app.ValidateConfig()
	require.Error(t, err)
	require.Contains(t, err.Error(), "not a valid project name")
	app.Name = appName

	app.Type = "potato"
	err = app.ValidateConfig()
	require.Error(t, err)
	require.Contains(t, err.Error(), "invalid app type")
	app.Type = appType

	app.PHPVersion = "1.1"
	err = app.ValidateConfig()
	require.Error(t, err)
	require.Contains(t, err.Error(), "unsupported PHP")
	app.PHPVersion = nodeps.PHPDefault

	app.WebserverType = "server"
	err = app.ValidateConfig()
	require.Error(t, err)
	require.Contains(t, err.Error(), "unsupported webserver type")
	app.WebserverType = nodeps.WebserverDefault

	// PHP <= 7.3 can't authenticate against MySQL 9+, which removed the
	// mysql_native_password plugin that those old PHP mysqlnd builds require.
	appDatabase := app.Database
	app.Database = ddevapp.DatabaseDesc{Type: nodeps.MySQL, Version: nodeps.MySQL97}
	for _, phpVersion := range []string{nodeps.PHP56, nodeps.PHP70, nodeps.PHP71, nodeps.PHP72, nodeps.PHP73} {
		app.PHPVersion = phpVersion
		err = app.ValidateConfig()
		require.Error(t, err)
		require.Contains(t, err.Error(), "mysql_native_password")
	}
	app.PHPVersion = nodeps.PHP74
	err = app.ValidateConfig()
	require.NoError(t, err)
	app.Database = ddevapp.DatabaseDesc{Type: nodeps.MySQL, Version: nodeps.MySQL84}
	app.PHPVersion = nodeps.PHP73
	err = app.ValidateConfig()
	require.NoError(t, err)
	app.Database = appDatabase
	app.PHPVersion = nodeps.PHPDefault

	app.NodeJSVersion = "  "
	err = app.ValidateConfig()
	require.Error(t, err)
	require.Contains(t, err.Error(), "invalid nodejs_version")
	app.NodeJSVersion = nodeps.NodeJSDefault

	app.NodeJSVersion = ""
	err = app.ValidateConfig()
	require.NoError(t, err)
	app.NodeJSVersion = nodeps.NodeJSDefault

	app.AdditionalHostnames = []string{"good", "b@d"}
	err = app.ValidateConfig()
	require.Error(t, err)
	require.Contains(t, err.Error(), "invalid hostname")
	app.AdditionalHostnames = []string{}

	// web_extra_exposed_ports shouldn't allow duplicate names for different config items
	app.WebExtraExposedPorts = []ddevapp.WebExposedPort{
		{Name: "foo", WebContainerPort: 3000, HTTPPort: 3000, HTTPSPort: 3001},
		{Name: "foo", WebContainerPort: 4000, HTTPPort: 4000, HTTPSPort: 4001},
	}
	err = app.ValidateConfig()
	require.Error(t, err)
	require.Contains(t, err.Error(), "duplicate 'name: foo'")
	// web_extra_exposed_ports shouldn't allow not specified ports (for example, container_port: 0)
	app.WebExtraExposedPorts = []ddevapp.WebExposedPort{
		{Name: "foo", WebContainerPort: 0, HTTPPort: 3000, HTTPSPort: 3001},
	}
	err = app.ValidateConfig()
	require.Error(t, err)
	require.Contains(t, err.Error(), "invalid 'container_port: 0'")
	// web_extra_exposed_ports shouldn't allow wrong ports (for example, container_port: 123456)
	app.WebExtraExposedPorts = []ddevapp.WebExposedPort{
		{Name: "foo", WebContainerPort: 123456, HTTPPort: 3000, HTTPSPort: 3001},
	}
	err = app.ValidateConfig()
	require.Error(t, err)
	require.Contains(t, err.Error(), "invalid 'container_port: 123456'")
	// web_extra_exposed_ports shouldn't allow the same port for the same config item http_port/https_port
	app.WebExtraExposedPorts = []ddevapp.WebExposedPort{
		{Name: "foo", WebContainerPort: 3000, HTTPPort: 3000, HTTPSPort: 3000},
	}
	err = app.ValidateConfig()
	require.Error(t, err)
	require.Contains(t, err.Error(), "same 'http_port: 3000' and 'https_port: 3000'")
	// web_extra_exposed_ports shouldn't allow the same port for different config items container_port/container_port
	app.WebExtraExposedPorts = []ddevapp.WebExposedPort{
		{Name: "foo", WebContainerPort: 3000, HTTPPort: 3000, HTTPSPort: 3001},
		{Name: "bar", WebContainerPort: 3000, HTTPPort: 4000, HTTPSPort: 4001},
	}
	err = app.ValidateConfig()
	require.Error(t, err)
	require.Contains(t, err.Error(), "duplicate 'container_port: 3000'")
	// web_extra_exposed_ports shouldn't allow the same port for different config items http_port/http_port
	app.WebExtraExposedPorts = []ddevapp.WebExposedPort{
		{Name: "foo", WebContainerPort: 3000, HTTPPort: 3000, HTTPSPort: 3001},
		{Name: "bar", WebContainerPort: 4000, HTTPPort: 3000, HTTPSPort: 4001},
	}
	err = app.ValidateConfig()
	require.Error(t, err)
	require.Contains(t, err.Error(), "duplicate 'http_port: 3000'")
	// web_extra_exposed_ports shouldn't allow the same port for different config items https_port/https_port
	app.WebExtraExposedPorts = []ddevapp.WebExposedPort{
		{Name: "foo", WebContainerPort: 3000, HTTPPort: 3000, HTTPSPort: 3001},
		{Name: "bar", WebContainerPort: 4000, HTTPPort: 4000, HTTPSPort: 3001},
	}
	err = app.ValidateConfig()
	require.Error(t, err)
	require.Contains(t, err.Error(), "duplicate 'https_port: 3001'")
	// web_extra_exposed_ports shouldn't allow the same port for the same config item container_port/http_port
	app.WebExtraExposedPorts = []ddevapp.WebExposedPort{
		{Name: "foo", WebContainerPort: 3000, HTTPPort: 3000, HTTPSPort: 3001},
		{Name: "bar", WebContainerPort: 4000, HTTPPort: 3001, HTTPSPort: 4001},
	}
	err = app.ValidateConfig()
	require.Error(t, err)
	require.Contains(t, err.Error(), "duplicate 'http_port: 3001'")
	// web_extra_exposed_ports shouldn't allow the same port for different config items container_port/https_port
	app.WebExtraExposedPorts = []ddevapp.WebExposedPort{
		{Name: "foo", WebContainerPort: 3000, HTTPPort: 3000, HTTPSPort: 3001},
		{Name: "bar", WebContainerPort: 4000, HTTPPort: 4000, HTTPSPort: 3000},
	}
	err = app.ValidateConfig()
	require.Error(t, err)
	require.Contains(t, err.Error(), "duplicate 'https_port: 3000'")
	app.WebExtraExposedPorts = nil

	app.AdditionalFQDNs = []string{"good.com", "b@d.com"}
	err = app.ValidateConfig()
	require.Error(t, err)
	require.Contains(t, err.Error(), "invalid hostname")
	app.AdditionalFQDNs = []string{}

	// Timezone validation isn't possible on Windows.
	if !nodeps.IsWindows() {
		app.Timezone = "xxx"
		err = app.ValidateConfig()
		require.Error(t, err)
		app.Timezone = "America/Chicago"
		err = app.ValidateConfig()
		require.NoError(t, err)
		app.Timezone = ""
	}

	// Make sure that wildcards work
	app.AdditionalHostnames = []string{"x", "*.any"}
	err = app.ValidateConfig()
	require.NoError(t, err)
	err = app.WriteConfig()
	require.NoError(t, err)
	// This seems to completely fail on git-bash/Windows/mutagen (which don't run by default here)
	// This apparently started failing with Docker Desktop 4.19.0
	// rfay 2023-05-02

	// We need the files loaded for the static expectation
	if site.FilesTarballURL != "" {
		_, tarballPath, err := testcommon.GetCachedArchive(site.Name, "local-tarballs-files", "", site.FilesTarballURL)
		require.NoError(t, err)
		err = app.ImportFiles("", tarballPath, "")
		require.NoError(t, err)
	}

	err = app.Start()
	require.NoError(t, err)
	err = app.MutagenSyncFlush()
	require.NoError(t, err)
	staticURI := site.Safe200URIWithExpectation.URI
	// Use the router's HTTP port, which isn't 80 on providers that can't bind privileged ports
	port := ""
	if p := app.GetPrimaryRouterHTTPPort(); p != "" && p != "80" {
		port = ":" + p
	}
	_, _, err = testcommon.GetLocalHTTPResponse(t, "http://x.ddev.site"+port+"/"+staticURI)
	require.NoError(t, err)
	_, _, err = testcommon.GetLocalHTTPResponse(t, "http://somethjingrandom.any.ddev.site"+port+"/"+staticURI)
	require.NoError(t, err)

	// Make sure that a bare "*" in the additional_hostnames does *not* work
	app.AdditionalHostnames = []string{"x", "*"}
	err = app.ValidateConfig()
	require.Error(t, err)
	app.AdditionalHostnames = []string{}
}

// TestHostnameVariables checks that additional_hostnames and additional_fqdns
// expand the project's variables, and that config.yaml keeps the variables.
func TestHostnameVariables(t *testing.T) {
	projDir := t.TempDir()
	t.Cleanup(func() {
		_ = globalconfig.RemoveProjectInfo("renamed")
	})
	require.NoError(t, os.MkdirAll(filepath.Join(projDir, ".ddev"), 0755))
	config := `name: Vars-Site
type: php
project_tld: example.test
additional_hostnames:
  - admin.${DDEV_SITENAME}
  - public-$DDEV_SITENAME
  - ${DDEV_PROJECT}-docs
  - "*.${DDEV_SITENAME}"
  - plain
additional_fqdns:
  - ui.${DDEV_SITENAME}.${DDEV_TLD}
  - ${DDEV_SITENAME}.example.com
`
	require.NoError(t, os.WriteFile(filepath.Join(projDir, ".ddev", "config.yaml"), []byte(config), 0644))

	app, err := ddevapp.NewApp(projDir, true)
	require.NoError(t, err)
	require.NoError(t, app.ValidateConfig())
	require.Subset(t, app.GetHostnames(), []string{
		"vars-site.example.test",
		"admin.vars-site.example.test",
		"public-vars-site.example.test",
		"vars-site-docs.example.test",
		"*.vars-site.example.test",
		"plain.example.test",
		"ui.vars-site.example.test",
		"vars-site.example.com",
	})

	app.Name = "renamed"
	require.NoError(t, app.WriteConfig())
	app, err = ddevapp.NewApp(projDir, true)
	require.NoError(t, err)
	require.Contains(t, app.AdditionalHostnames, "admin.${DDEV_SITENAME}")
	require.Contains(t, app.AdditionalFQDNs, "ui.${DDEV_SITENAME}.${DDEV_TLD}")
	require.Contains(t, app.GetHostnames(), "admin.renamed.example.test")
	require.NotContains(t, app.GetHostnames(), "admin.vars-site.example.test")

	for _, bad := range []string{"${DDEV_HOSTNAME}", "a.$HOME", "a.${DDEV_SITENAME:-x}", "a.$${DDEV_SITENAME}", "${}a", "a.${DDEV_SITENAME", "a$"} {
		app.AdditionalHostnames, app.AdditionalFQDNs = []string{bad}, nil
		require.ErrorContains(t, app.ValidateConfig(), "unsupported variable in hostname '"+bad+"'", "additional_hostnames: %s", bad)
		app.AdditionalHostnames, app.AdditionalFQDNs = nil, []string{bad}
		require.ErrorContains(t, app.ValidateConfig(), "unsupported variable in hostname '"+bad+"'", "additional_fqdns: %s", bad)
	}

	for _, bad := range []string{"ui.${DDEV_SITENAME}.${DDEV_TLD}", "ui.$DDEV_TLD"} {
		app.AdditionalHostnames, app.AdditionalFQDNs = []string{bad}, nil
		require.ErrorContains(t, app.ValidateConfig(), "'"+bad+"' in additional_hostnames")
	}

	// Without the router, hostnames are not used or validated
	app.OmitContainersGlobal = []string{globalconfig.DdevRouterContainer}
	require.NoError(t, app.ValidateConfig())
}

// TestWriteConfig tests writing config values to file
func TestWriteConfig(t *testing.T) {
	assert := asrt.New(t)

	pwd, _ := os.Getwd()

	projDir, err := filepath.Abs(testcommon.CreateTmpDir("TestWriteConfig"))
	require.NoError(t, err)

	err = fileutil.CopyDir("./testdata/TestWriteConfig/.ddev", filepath.Join(projDir, ".ddev"))
	require.NoError(t, err)

	app, err := ddevapp.NewApp(projDir, true)
	assert.NoError(err)
	err = os.Chdir(projDir)
	assert.NoError(err)

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.Chdir(pwd)
		assert.NoError(err)
		_ = os.RemoveAll(projDir)
	})

	// The default NewApp read should read config overrides, so we should have "config.extra.yaml"
	// as the APIVersion
	assert.Equal("drupal9", app.Type)

	// However, if we ReadConfig() without includeOverrides, we should get "php" as the type
	app, err = ddevapp.NewApp(projDir, false)
	assert.NoError(err)
	assert.Equal("php", app.Type)

	err = app.WriteConfig()
	assert.NoError(err)

	// Now read the config we wrote; it should have type php because ignored overrides.
	_, err = app.ReadConfig(false)
	assert.NoError(err)
	// app.WriteConfig() writes the version.DdevVersion to the updated config.yaml
	assert.Equal("php", app.Type)
}

// TestConfigOverrideDetection tests to make sure we tell them about config overrides.
func TestConfigOverrideDetection(t *testing.T) {
	if nodeps.IsWindows() {
		t.Skip("Skipping because unreliable on Windows")
	}
	testDataDdevDir := filepath.Join("testdata", t.Name(), ".ddev")

	assert := asrt.New(t)
	app := &ddevapp.DdevApp{}
	origDir, _ := os.Getwd()

	site := TestSites[0]
	err := os.Chdir(site.Dir)
	require.NoError(t, err)

	defer util.TimeTrackC(fmt.Sprintf("%s ConfigOverrideDetection", site.Name))()

	// Copy test overrides into the project .ddev directory
	for _, item := range []string{"nginx", "nginx_full", "apache", "php", "mutagen", "mysql", "web-build", "web-entrypoint.d"} {
		_ = os.RemoveAll(filepath.Join(site.Dir, ".ddev", item))
		err := fileutil.CopyDir(filepath.Join(origDir, testDataDdevDir, item), filepath.Join(site.Dir, ".ddev", item))
		require.NoError(t, err)
	}

	testcommon.ClearDockerEnv()
	err = app.Init(site.Dir)
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = app.Stop(true, false)
		for _, item := range []string{"nginx", "nginx_full", "apache", "php", "mutagen", "mysql", "web-build", "web-entrypoint.d"} {
			f := app.GetConfigPath(item)
			err = os.RemoveAll(f)
			if err != nil {
				t.Logf("failed to delete %s: %v", f, err)
			}
		}
		_ = os.Chdir(origDir)
	})

	stdoutFunc, err := util.CaptureOutputToFile()
	assert.NoError(err)
	startErr := app.Start()
	stdout := stdoutFunc()

	var logs, health string
	if startErr != nil {
		logs, health, _ = ddevapp.GetErrLogsFromApp(app, startErr)
	}

	require.NoError(t, startErr, "app.Start() did not succeed: output:\n=====\n%s\n===== health:\n========= health =======\n%s\n========\n===== logs:\n========= logs =======\n%s\n========\n", stdout, health, logs)

	// start prints this only with DDEV_VERBOSE under DDEV_NONINTERACTIVE, as in CI.
	customConfig, _ := app.CheckCustomConfig(false)

	for _, configFile := range []string{"mysql-collation.cnf", "php-override.ini", "web-entrypoint-dosomething.sh", "Dockerfile.something", "Dockerfile", "pre.Dockerfile.somethingelse"} {
		require.Contains(t, customConfig, configFile, "did not find %s listed in custom configuration", configFile)
	}

	switch app.WebserverType {
	case nodeps.WebserverApacheFPM:
		require.Contains(t, customConfig, "apache-site.conf")
		require.NotContains(t, customConfig, "nginx-site.conf")
		require.NotContains(t, customConfig, "nginx-snippet.conf")

	case nodeps.WebserverNginxFPM:
		require.Contains(t, customConfig, "nginx-site.conf")
		require.Contains(t, customConfig, "nginx-snippet.conf")
		require.NotContains(t, customConfig, "apache-site.conf")

	default:
		t.Fatalf("Unknown WebserverType: %s", app.WebserverType)
	}

	if app.IsMutagenEnabled() {
		require.Contains(t, customConfig, "mutagen.yml")
	}
	require.Contains(t, customConfig, "Custom configuration is updated")
}

// TestPHPOverrides tests to make sure that PHP overrides work in all webservers.
func TestPHPOverrides(t *testing.T) {
	if nodeps.IsAppleSilicon() || dockerutil.IsColima() || dockerutil.IsLima() || dockerutil.IsRancherDesktop() {
		t.Skip("Skipping on Apple Silicon/Lima/Colima to ignore problems with 'connection reset by peer or connection refused'")
	}

	assert := asrt.New(t)
	origDir, _ := os.Getwd()
	app := &ddevapp.DdevApp{}

	site := TestSites[0]

	err := os.Chdir(site.Dir)
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = app.Stop(true, false)
		err = os.Chdir(origDir)
		assert.NoError(err)
	})
	runTime := util.TimeTrackC(fmt.Sprintf("%s %s", site.Name, t.Name()))

	testcommon.ClearDockerEnv()
	err = app.Init(site.Dir)
	assert.NoError(err)
	err = app.Stop(true, false)
	require.NoError(t, err)

	// Copy test overrides into the project .ddev directory
	err = copy2.Copy(filepath.Join(origDir, "testdata/"+t.Name()+"/.ddev/php"), filepath.Join(site.Dir, ".ddev/php"))
	assert.NoError(err)
	err = fileutil.CopyFile(filepath.Join(origDir, "testdata/"+t.Name()+"/phpinfo.php"), filepath.Join(app.AppRoot, app.Docroot, "phpinfo.php"))
	assert.NoError(err)

	// And when we're done, we have to clean those out again.
	t.Cleanup(func() {
		runTime()
		err = os.Chdir(origDir)
		assert.NoError(err)
		err = app.Stop(true, false)
		assert.NoError(err)

		err = os.RemoveAll(filepath.Join(app.AppRoot, ".ddev/php"))
		if err != nil {
			t.Logf("failed to remove .ddev/php: %v", err)
		}
		err = os.RemoveAll(filepath.Join(app.AppRoot, app.Docroot, "phpinfo.php"))
		if err != nil {
			t.Logf("failed to remove phpinfo.php: %v", err)
		}
	})

	startErr := app.StartAndWait(5)
	assert.NoError(startErr)
	if startErr != nil {
		logs, health, _ := ddevapp.GetErrLogsFromApp(app, startErr)
		t.Fatalf("============== health from app.StartAndWait() ==============\n%s\n============== logs from app.StartAndWait() ==============\n%s\n", health, logs)
	}

	err = app.MutagenSyncFlush()
	require.NoError(t, err, "failed to flush Mutagen sync")
	testcommon.AssertLocalHTTPContent(t, app.GetHTTPURL()+"/phpinfo.php", `max_input_time</td><td class="v">999`,
		testcommon.WithMessagef("phpinfo should reflect the max_input_time=999 PHP override"),
	)
}

// TestPHPConfig checks some key PHP configuration items
func TestPHPConfig(t *testing.T) {
	if dockerutil.IsColima() || dockerutil.IsLima() || dockerutil.IsRancherDesktop() {
		t.Skip("skipping on Lima/Colima/Rancher because of unpredictable behavior, unable to connect")
	}
	if nodeps.IsAppleSilicon() && dockerutil.IsDockerDesktop() && nodeps.IsEnvFalse("DDEV_RUN_TEST_ANYWAY") {
		t.Skip("Skipping on Docker Desktop/Apple Silicon to ignore problems with 'connection reset by peer'")
	}
	testcommon.SkipUnlessDefaultEnvironment(t)
	assert := asrt.New(t)
	origDir, _ := os.Getwd()
	app := &ddevapp.DdevApp{}
	site := TestSites[0]
	err := os.Chdir(site.Dir)
	require.NoError(t, err)

	testcommon.ClearDockerEnv()
	err = app.Init(site.Dir)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = os.Chdir(origDir)
		err = app.Stop(true, false)
		assert.NoError(err)
		_ = os.Remove(filepath.Join(app.AppRoot, ".ddev", ".env"))
		_ = os.Remove(filepath.Join(app.AppRoot, "phpinfo.php"))
	})

	// Most of the time there's no reason to do all versions of PHP
	// so we can subtract those if GOTEST_SHORT==""
	phpKeys := nodeps.GetValidPHPVersions()
	exclusions := []string{nodeps.PHP56, nodeps.PHP70, nodeps.PHP71, nodeps.PHP72, nodeps.PHP73, nodeps.PHP74, nodeps.PHP80, nodeps.PHP81, nodeps.PHP82}
	if testcommon.IsGotestShort(t) {
		phpKeys = util.SubtractSlices(phpKeys, exclusions)
	}

	// Skip the PHP versions listed in DDEV_EMBARGO_PHP_VERSIONS, e.g. "8.4|8.3"
	var embargoedVersions []string
	for _, v := range phpKeys {
		if util.IsPHPVersionEmbargoed(v) {
			embargoedVersions = append(embargoedVersions, v)
		}
	}
	if len(embargoedVersions) > 0 {
		t.Logf("Skipping PHP versions embargoed by DDEV_EMBARGO_PHP_VERSIONS=%s: %v", os.Getenv("DDEV_EMBARGO_PHP_VERSIONS"), embargoedVersions)
		phpKeys = util.SubtractSlices(phpKeys, embargoedVersions)
	}

	sort.Strings(phpKeys)

	err = fileutil.CopyFile(filepath.Join(origDir, "testdata/"+t.Name()+"/.ddev/.env"), filepath.Join(site.Dir, ".ddev/.env"))
	require.NoError(t, err)
	err = fileutil.CopyFile(filepath.Join(origDir, "testdata/"+t.Name()+"/phpinfo.php"), filepath.Join(site.Dir, site.Docroot, "phpinfo.php"))
	require.NoError(t, err)

	for _, v := range phpKeys {
		app.PHPVersion = v
		// tidy is built from the php source package, so it exists as soon as a new PHP version does
		app.WebImageExtraPackages = []string{"php" + app.PHPVersion + "-tidy"}
		err = app.Restart()
		require.NoError(t, err)

		t.Logf("============= PHP version=%s ================", v)

		out, _, err := app.Exec(&ddevapp.ExecOpts{
			Cmd: "php --version",
		})
		require.NoError(t, err)
		assert.Contains(out, v)

		// Look for problems with serialize_precision,https://github.com/ddev/ddev/issues/5092
		out, _, err = app.Exec(&ddevapp.ExecOpts{
			Cmd: `php -r "var_dump(0.6);"`,
		})
		require.NoError(t, err)
		out = strings.Trim(out, "\n")
		require.Contains(t, out, `float(0.6)`)

		// Verify that environment variables are available in php-fpm
		out, _, err = testcommon.GetLocalHTTPResponse(t, app.GetHTTPURL()+"/phpinfo.php")
		require.NoError(t, err)
		assert.Contains(out, "phpversion="+v)
		// Make sure that php-fpm isn't clearing environment variables
		assert.Contains(out, "IS_DDEV_PROJECT=true")
		// Make sure the .ddev/.env file works
		assert.Contains(out, "SOMEENV=someenv-value")
		assert.Contains(out, "DOLLAR_SINGLE_QUOTES=$SOMEENV $ sign")
		assert.Contains(out, "DOLLAR_DOUBLE_QUOTES=someenv-value $ sign")
		assert.Contains(out, "DOLLAR_DOUBLE_QUOTES_ESCAPED=$SOMEENV $ sign")

		// This list does not contain all expected, as php5.6 is missing some, etc.
		expectedExtensions := []string{"apcu", "bcmath", "bz2", "curl", "gd", "imagick", "intl", "ldap", "mbstring", "pgsql", "readline", "soap", "sqlite3", "tidy", "uploadprogress", "xml", "xmlrpc", "zip"}
		for _, e := range expectedExtensions {
			assert.Contains(out, fmt.Sprintf(`,%s,`, e))
		}
	}

	err = app.Stop(true, false)
	require.NoError(t, err)
}

// TestPostgresConfigOverride makes sure that overriding Postgres config works
func TestPostgresConfigOverride(t *testing.T) {
	assert := asrt.New(t)
	origDir, _ := os.Getwd()
	tmpDir := testcommon.CreateTmpDir(t.Name())
	err := os.Chdir(tmpDir)
	require.NoError(t, err)

	app, err := ddevapp.NewApp(tmpDir, false)
	require.NoError(t, err)
	app.Name = t.Name()
	app.Database = ddevapp.DatabaseDesc{Type: nodeps.Postgres, Version: nodeps.PostgresDefaultVersion}
	err = app.WriteConfig()
	require.NoError(t, err)

	t.Cleanup(func() {
		err = os.Chdir(origDir)
		assert.NoError(err)
		err = app.Stop(true, false)
		assert.NoError(err)
		_ = os.RemoveAll(tmpDir)
	})

	err = app.Start()
	require.NoError(t, err)

	out, stderr, err := app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     `psql -t -c "SELECT setting FROM pg_settings WHERE name='max_connections'"`,
	})
	assert.NoError(err)
	assert.Equal(" 100\n\n", out, "out: %s, stderr: %s", out, stderr)

	cfg, err := fileutil.ReadFileIntoString(app.GetConfigPath("postgres/postgresql.conf"))
	require.NoError(t, err)
	cfg = strings.ReplaceAll(cfg, "#ddev-generated", "#")
	cfg = strings.ReplaceAll(cfg, `max_connections = 100`, `max_connections = 200`)
	err = fileutil.TemplateStringToFile(cfg, nil, app.GetConfigPath("postgres/postgresql.conf"))
	require.NoError(t, err)
	err = app.Restart()
	require.NoError(t, err)
	out, stderr, err = app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     `psql -t -c "SELECT setting FROM pg_settings WHERE name='max_connections'"`,
	})
	assert.NoError(err)
	assert.Equal(" 200\n\n", out, "out: %s, stderr: %s", out, stderr)
}

// TestPostgresSnapshotRestore restores a PostgreSQL 17 snapshot. In 15-17 the restore
// writes to /etc/postgresql/conf.d, which upstream images give to root, not postgres.
// It isn't skipped with GOTEST_SHORT, so it runs on macOS, where the host gid
// (usually 20) is already taken in the image and the user gets another group;
// TestDdevAllDatabases covers every version, but only where GOTEST_SHORT is unset.
func TestPostgresSnapshotRestore(t *testing.T) {
	origDir, _ := os.Getwd()
	tmpDir := testcommon.CreateTmpDir(t.Name())
	err := os.Chdir(tmpDir)
	require.NoError(t, err)

	app, err := ddevapp.NewApp(tmpDir, false)
	require.NoError(t, err)
	app.Name = t.Name()
	app.Database = ddevapp.DatabaseDesc{Type: nodeps.Postgres, Version: nodeps.Postgres17}
	err = app.WriteConfig()
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = os.Chdir(origDir)
		_ = app.Stop(true, false)
		_ = os.RemoveAll(tmpDir)
	})

	err = app.Start()
	require.NoError(t, err)

	psql := func(sql string) (string, error) {
		out, stderr, err := app.Exec(&ddevapp.ExecOpts{Service: "db", Cmd: `psql -tA -c "` + sql + `"`})
		if err != nil {
			return out, fmt.Errorf("%v, stderr=%s", err, stderr)
		}
		return out, nil
	}

	_, err = psql("CREATE TABLE snapshot_restore_test (x int); INSERT INTO snapshot_restore_test VALUES (42);")
	require.NoError(t, err)
	_, err = app.Snapshot(t.Name(), false)
	require.NoError(t, err)
	_, err = psql("DROP TABLE snapshot_restore_test;")
	require.NoError(t, err)

	err = app.RestoreSnapshot(t.Name(), false)
	require.NoError(t, err)
	out, err := psql("SELECT x FROM snapshot_restore_test;")
	require.NoError(t, err)
	require.Equal(t, "42", strings.TrimRight(out, "\r\n"))
}

// TestExtraPackages tests to make sure that *extra_packages config.yaml directives
// work (and are overridden by *-build/Dockerfile).
func TestExtraPackages(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	assert := asrt.New(t)
	app := &ddevapp.DdevApp{}

	site := TestSites[0]
	switchDir := site.Chdir()
	defer switchDir()

	runTime := util.TimeTrackC(fmt.Sprintf("%s %s", site.Name, t.Name()))

	err := app.Init(site.Dir)
	assert.NoError(err)
	err = app.Stop(true, false)
	assert.NoError(err)

	// Make sure no "-built" items are still hanging around
	command := fmt.Sprintf("docker rmi -f %s-%s-built %s-%s-built", app.WebImage, app.Name, app.GetDBImage(), app.Name)
	_, _ = exec.RunCommand("bash", []string{"-c", command})

	t.Cleanup(func() {
		runTime()
		_ = app.Stop(true, false)
		app.WebImageExtraPackages = nil
		app.DBImageExtraPackages = nil
		_ = app.WriteConfig()
		_ = fileutil.RemoveContents(app.GetConfigPath("web-build"))
		_ = fileutil.RemoveContents(app.GetConfigPath("db-build"))
		command := fmt.Sprintf("docker rmi -f %s-%s-built %s-%s-built >/dev/null 2>&1", app.WebImage, app.Name, app.GetDBImage(), app.Name)
		_, _ = exec.RunCommand("bash", []string{"-c", command})
	})

	// Set up local apt repositories with fake packages so the test does not depend on external repos.
	// pre.Dockerfile.fake-ddev-test runs after FROM but before the extra_packages apt-get install.
	// dpkg-deb is part of the dpkg package (always present in Debian images) so no network is needed.
	webBuildDir := app.GetConfigPath("web-build")
	dbBuildDir := app.GetConfigPath("db-build")
	err = os.MkdirAll(webBuildDir, 0755)
	require.NoError(t, err)
	err = os.MkdirAll(dbBuildDir, 0755)
	require.NoError(t, err)

	// fake-ddev-test-bind9-dnsutils: only needs to appear in the dpkg status database (dpkg -s check), no real binary required.
	webPreDockerfile := `RUN mkdir -p /var/local-apt-repo /tmp/fakepkg/DEBIAN && \
    printf 'Package: fake-ddev-test-bind9-dnsutils\nVersion: 1:9.18.0-1\nArchitecture: all\nMaintainer: fake\nDescription: fake\n' > /tmp/fakepkg/DEBIAN/control && \
    dpkg-deb --build /tmp/fakepkg /var/local-apt-repo/fake-ddev-test-bind9-dnsutils.deb && \
    size=$(stat -c%s /var/local-apt-repo/fake-ddev-test-bind9-dnsutils.deb) && \
    md5=$(md5sum /var/local-apt-repo/fake-ddev-test-bind9-dnsutils.deb | awk '{print $1}') && \
    sha256=$(sha256sum /var/local-apt-repo/fake-ddev-test-bind9-dnsutils.deb | awk '{print $1}') && \
    printf "Package: fake-ddev-test-bind9-dnsutils\nVersion: 1:9.18.0-1\nArchitecture: all\nFilename: fake-ddev-test-bind9-dnsutils.deb\nSize: ${size}\nMD5sum: ${md5}\nSHA256: ${sha256}\nDescription: fake\n\n" > /var/local-apt-repo/Packages && \
    gzip -c /var/local-apt-repo/Packages > /var/local-apt-repo/Packages.gz && \
    rm -rf /etc/apt/sources.list /etc/apt/sources.list.d && mkdir -p /etc/apt/sources.list.d && \
    printf 'Types: deb\nURIs: file:///var/local-apt-repo\nSuites: ./\nTrusted: yes\n' > /etc/apt/sources.list.d/fake-ddev-test.sources
`
	err = os.WriteFile(filepath.Join(webBuildDir, "pre.Dockerfile.fake-ddev-test"), []byte(webPreDockerfile), 0644)
	require.NoError(t, err)

	// fake-ddev-test-sudo: needs an actual binary at /usr/bin/fake-ddev-test-sudo because the test runs "command -v <pkg>".
	dbPreDockerfile := `RUN mkdir -p /var/local-apt-repo /tmp/fakepkg/DEBIAN /tmp/fakepkg/usr/bin && \
    printf 'Package: fake-ddev-test-sudo\nVersion: 1.9.0-1\nArchitecture: all\nMaintainer: fake\nDescription: fake\n' > /tmp/fakepkg/DEBIAN/control && \
    printf '#!/bin/sh\nexec "$@"\n' > /tmp/fakepkg/usr/bin/fake-ddev-test-sudo && chmod 755 /tmp/fakepkg/usr/bin/fake-ddev-test-sudo && \
    dpkg-deb --build /tmp/fakepkg /var/local-apt-repo/fake-ddev-test-sudo.deb && \
    size=$(stat -c%s /var/local-apt-repo/fake-ddev-test-sudo.deb) && \
    md5=$(md5sum /var/local-apt-repo/fake-ddev-test-sudo.deb | awk '{print $1}') && \
    sha256=$(sha256sum /var/local-apt-repo/fake-ddev-test-sudo.deb | awk '{print $1}') && \
    printf "Package: fake-ddev-test-sudo\nVersion: 1.9.0-1\nArchitecture: all\nFilename: fake-ddev-test-sudo.deb\nSize: ${size}\nMD5sum: ${md5}\nSHA256: ${sha256}\nDescription: fake\n\n" > /var/local-apt-repo/Packages && \
    gzip -c /var/local-apt-repo/Packages > /var/local-apt-repo/Packages.gz && \
    rm -rf /etc/apt/sources.list /etc/apt/sources.list.d && mkdir -p /etc/apt/sources.list.d && \
    printf 'Types: deb\nURIs: file:///var/local-apt-repo\nSuites: ./\nTrusted: yes\n' > /etc/apt/sources.list.d/fake-ddev-test.sources
`
	err = os.WriteFile(filepath.Join(dbBuildDir, "pre.Dockerfile.fake-ddev-test"), []byte(dbPreDockerfile), 0644)
	require.NoError(t, err)

	// Start and make sure that the packages don't exist already
	err = app.Start()
	require.NoError(t, err)

	addedDBPackage := "fake-ddev-test-sudo"
	addedWebPackage := "fake-ddev-test-bind9-dnsutils"

	// Test db container to make sure the fake package is not in there at beginning
	_, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     fmt.Sprintf("command -v %s 2>/dev/null", addedDBPackage),
	})
	assert.Error(err)
	assert.Contains(err.Error(), "exit status 1")

	// Test web container to make sure we don't have the test package already
	_, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "web",
		Cmd:     fmt.Sprintf("dpkg -s %s >/dev/null 2>&1", addedWebPackage),
	})
	assert.Error(err)
	assert.Contains(err.Error(), "exit status 1")

	// Now add the packages and start again, they should be in there
	app.WebImageExtraPackages = []string{addedWebPackage}
	app.DBImageExtraPackages = []string{addedDBPackage}
	err = app.Restart()
	require.NoError(t, err)

	stdout, stderr, err := app.Exec(&ddevapp.ExecOpts{
		Service: "web",
		Cmd:     "dpkg -s " + addedWebPackage,
	})
	assert.NoError(err, "dpkg -s %s failed", app.PHPVersion, addedWebPackage, stdout, stderr)

	stdout, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     "command -v " + addedDBPackage,
	})
	assert.NoError(err)
	assert.Equal(fmt.Sprintf("/usr/bin/%s", addedDBPackage), strings.Trim(stdout, "\r\n"))
}

// TestTimezoneConfig tests to make sure setting timezone config takes effect in the container.
func TestTimezoneConfig(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	app := &ddevapp.DdevApp{}

	site := TestSites[0]
	switchDir := site.Chdir()
	defer switchDir()

	runTime := util.TimeTrackC(fmt.Sprintf("%s %s", t.Name(), site.Name))

	err := app.Init(site.Dir)
	require.NoError(t, err)
	err = app.Stop(true, false)
	require.NoError(t, err)

	t.Cleanup(func() {
		err = app.Stop(true, false)
		require.NoError(t, err)
	})

	// Without timezone set, we should find Etc/UTC on Windows
	hostTimezoneAbbr := "UTC"
	hostTimezone := "UTC"
	// Without timezone set, we should automatically detect local timezone on Linux, WSL2 and macOS.
	// Read it before clearing TZ: Go loads time.Local on first use, and TZ="" makes it UTC.
	if !nodeps.IsWindows() {
		hostTimezoneAbbr, _ = time.Now().In(time.Local).Zone()
	}

	// Start test with empty timezone env
	t.Setenv("TZ", "")
	if !nodeps.IsWindows() {
		hostTimezone, _ = util.GetLocalTimezone()
	}

	err = app.Start()
	require.NoError(t, err)
	inWebContainerTZData, _, err := app.Exec(&ddevapp.ExecOpts{
		Service: "web",
		Cmd:     "printf \"timezone=$(date +%Z)\n\" && php -r 'print \"phptz=\" . date_default_timezone_get();'",
	})
	require.NoError(t, err)
	// Container's /etc/localtime may symlink to either UTC or Universal (both are equivalent)
	validOutputs := []string{fmt.Sprintf("timezone=%s\nphptz=%s", hostTimezoneAbbr, hostTimezone)}
	if hostTimezoneAbbr == "UTC" {
		validOutputs = append(validOutputs, "timezone=Universal\nphptz=UTC")
	}
	require.Contains(t, validOutputs, inWebContainerTZData)

	// Make sure db container is also working
	inDBContainerTZData, _, err := app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     "echo -n timezone=$(date +%Z)",
	})
	require.NoError(t, err)
	// Container's /etc/localtime may symlink to either UTC or Universal (both are equivalent)
	validTimezones := []string{fmt.Sprintf("timezone=%s", hostTimezoneAbbr)}
	if hostTimezoneAbbr == "UTC" {
		validTimezones = append(validTimezones, "timezone=Universal")
	}
	require.Contains(t, validTimezones, inDBContainerTZData)

	// Explicitly test UTC timezone (which may report as "Universal")
	t.Setenv("TZ", "UTC")
	app.Timezone = ""
	err = app.Start()
	require.NoError(t, err)
	inWebContainerTZData, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "web",
		Cmd:     "printf \"timezone=$(date +%Z)\n\" && php -r 'print \"phptz=\" . date_default_timezone_get();'",
	})
	require.NoError(t, err)
	// Container's /etc/localtime may symlink to either UTC or Universal (both are equivalent)
	validUTCOutputs := []string{"timezone=UTC\nphptz=UTC", "timezone=Universal\nphptz=UTC"}
	require.Contains(t, validUTCOutputs, inWebContainerTZData)

	// Make sure db container also accepts UTC or Universal
	inDBContainerTZData, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     "echo -n timezone=$(date +%Z)",
	})
	require.NoError(t, err)
	validUTCTimezones := []string{"timezone=UTC", "timezone=Universal"}
	require.Contains(t, validUTCTimezones, inDBContainerTZData)

	// With timezone set, app.Timezone should be used first
	t.Setenv("TZ", "Europe/Rome")
	app.Timezone = "Europe/Paris"
	err = app.Start()
	require.NoError(t, err)
	inWebContainerTZData, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "web",
		Cmd:     "printf \"timezone=$(date +%Z)\n\" && php -r 'print \"phptz=\" . date_default_timezone_get();'",
	})
	require.NoError(t, err)
	require.Regexp(t, regexp.MustCompile("timezone=CES?T\nphptz=Europe/Paris"), inWebContainerTZData)

	// Make sure db container is also working with CET
	inDBContainerTZData, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     "echo -n timezone=$(date +%Z)",
	})
	require.NoError(t, err)
	require.Regexp(t, regexp.MustCompile("timezone=CES?T"), inDBContainerTZData)

	// With timezone set, TZ env should be used if app.Timezone is empty
	// US/Eastern is a legacy name for America/New_York but should still work
	t.Setenv("TZ", "US/Eastern")
	app.Timezone = ""
	err = app.Start()
	require.NoError(t, err)
	inWebContainerTZData, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "web",
		Cmd:     "printf \"timezone=$(date +%Z)\n\" && php -r 'print \"phptz=\" . date_default_timezone_get();'",
	})
	require.NoError(t, err)
	require.Regexp(t, regexp.MustCompile("timezone=E[SD]T\nphptz=US/Eastern"), inWebContainerTZData)

	// Make sure db container is also working with US/Eastern
	inDBContainerTZData, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "db",
		Cmd:     "echo -n timezone=$(date +%Z)",
	})
	require.NoError(t, err)
	require.Regexp(t, regexp.MustCompile("timezone=E[SD]T"), inDBContainerTZData)

	runTime()
}

// TestComposerVersionConfig tests to make sure setting Composer version takes effect in the container.
func TestComposerVersionConfig(t *testing.T) {
	testcommon.SkipIfGotestShort(t)

	assert := asrt.New(t)
	app := &ddevapp.DdevApp{}

	site := TestSites[0]
	switchDir := site.Chdir()
	defer switchDir()

	runTime := util.TimeTrackC(fmt.Sprintf("%s %s", t.Name(), site.Name))

	err := app.Init(site.Dir)
	assert.NoError(err)
	err = app.Stop(true, false)
	assert.NoError(err)

	t.Cleanup(func() {
		app.ComposerVersion = ""
		err = app.WriteConfig()
		assert.NoError(err)
		err = app.Stop(true, false)
		assert.NoError(err)
	})

	for _, testVersion := range []string{"2", "2.2", "2.5.5", "stable", "preview", "snapshot"} {
		app.ComposerVersion = testVersion
		err = app.Start()
		assert.NoError(err)

		stdout, _, err := app.Exec(&ddevapp.ExecOpts{
			Service: "web",
			Cmd:     "composer --version 2>/dev/null | awk '/Composer version/ {print $3;}'",
		})
		assert.NoError(err)

		// Ignore the non semantic versions for the moment e.g. stable or preview
		// TODO: Figure out a way to test version key words
		if isSemver(testVersion) {
			stdout = strings.TrimSpace(stdout)
			if strings.Count(testVersion, ".") < 2 {
				assert.Contains(stdout, testVersion, "Found wrong composer version, testVersion=%s, found='%s'", testVersion, stdout)
			} else {
				assert.Equal(testVersion, stdout, "Found wrong composer version, expected %s, found='%s'", testVersion, stdout)
			}
		}
	}

	runTime()
}

// TestCustomBuildDockerfiles tests to make sure that custom web-build and db-build
// Dockerfiles work properly
func TestCustomBuildDockerfiles(t *testing.T) {
	assert := asrt.New(t)
	app := &ddevapp.DdevApp{}

	site := TestSites[0]
	switchDir := site.Chdir()
	defer switchDir()

	// Create temporary XDG_CONFIG_HOME for isolated testing
	tmpXdgConfigHomeDir := testcommon.CopyGlobalDdevDir(t)
	defer testcommon.ResetGlobalDdevDir(t, tmpXdgConfigHomeDir)

	runTime := util.TimeTrackC(fmt.Sprintf("%s TestCustomBuildDockerfiles", site.Name))

	err := app.Init(site.Dir)
	assert.NoError(err)
	err = app.Stop(true, false)
	assert.NoError(err)

	t.Cleanup(func() {
		runTime()
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.RemoveAll(app.GetConfigPath("web-build"))
		assert.NoError(err)
		_ = os.RemoveAll(app.GetConfigPath("db-build"))
	})

	// Create simple dockerfiles with touch /var/tmp/added-by-<container>txt
	for _, item := range []string{"web", "db"} {
		err = fileutil.TemplateStringToFile("junkfile", nil, app.GetConfigPath(fmt.Sprintf("%s-build/junkfile", item)))
		assert.NoError(err)
		_ = os.MkdirAll(app.GetConfigPath(fmt.Sprintf("%s-build/customDir", item)), 0755)
		err = fileutil.TemplateStringToFile("junkfile2 in customDir", nil, app.GetConfigPath(fmt.Sprintf("%s-build/customDir/junkfile2", item)))
		assert.NoError(err)
		err = ddevapp.WriteImageDockerfile(app.GetConfigPath(item+"-build/Dockerfile"), []byte(`
RUN touch /var/tmp/`+"added-by-"+item+".txt"))
		assert.NoError(err)
		// Add also Dockerfile.* alternatives
		// Last one includes previously recommended ARG/FROM that needs to be removed
		err = ddevapp.WriteImageDockerfile(app.GetConfigPath(item+"-build/Dockerfile.test1"), []byte(`
ADD junkfile /
ADD customDir /customDir
RUN touch /var/tmp/`+"added-by-"+item+"-test1.txt"))
		assert.NoError(err)

		err = ddevapp.WriteImageDockerfile(app.GetConfigPath(item+"-build/Dockerfile.test2"), []byte(`
RUN touch /var/tmp/`+"added-by-"+item+"-test2.txt"))
		assert.NoError(err)

		// Testing pre.Dockerfile.*
		err = ddevapp.WriteImageDockerfile(app.GetConfigPath(item+"-build/pre.Dockerfile"), []byte(`
RUN touch /var/tmp/`+"added-by-"+item+"-pre.txt"))
		assert.NoError(err)

		// Testing that pre comes before post, we create a file on pre and remove
		// it on post
		err = ddevapp.WriteImageDockerfile(app.GetConfigPath(item+"-build/pre.Dockerfile.test4"), []byte(`
RUN touch /var/tmp/`+"added-by-"+item+"-test4.txt"))
		assert.NoError(err)
		err = ddevapp.WriteImageDockerfile(app.GetConfigPath(item+"-build/Dockerfile.test4"), []byte(`
RUN rm /var/tmp/`+"added-by-"+item+"-test4.txt"))
		assert.NoError(err)

		// Testing prepend.Dockerfile* with a simple multi-stage build
		err = ddevapp.WriteImageDockerfile(app.GetConfigPath(item+"-build/prepend.Dockerfile"), []byte(`
FROM busybox AS stage
`+
			`RUN touch /tmp/`+"added-by-busybox-"+item+"-stage.txt"+`
			 RUN touch /tmp/`+"added-by-busybox-"+item+"-stage-other.txt"))
		assert.NoError(err)
		err = ddevapp.WriteImageDockerfile(app.GetConfigPath(item+"-build/prepend.Dockerfile.test5"), []byte(`
ARG BASE_IMAGE="scratch"
FROM $BASE_IMAGE AS test5
`+
			`RUN touch /var/tmp/`+"added-by-"+item+"-test5.txt"))
		assert.NoError(err)

		err = ddevapp.WriteImageDockerfile(app.GetConfigPath(item+"-build/Dockerfile.test5"), []byte(`
COPY --from=stage /tmp/`+"added-by-busybox-"+item+"-stage.txt /var/tmp/"+"added-by-busybox-"+item+"-stage.txt"+`
COPY --from=test5 /var/tmp/`+"added-by-"+item+"-test5.txt /var/tmp/"+"added-by-"+item+"-test5.txt"))
		assert.NoError(err)

		// Testing global ~/.ddev/<service>-build/pre.Dockerfile support,
		// including a context file added via COPY from the global build directory.
		// WriteImageDockerfile is called first so it creates the directory.
		err = ddevapp.WriteImageDockerfile(filepath.Join(globalconfig.GetGlobalDdevDir(), item+"-build", "pre.Dockerfile.global"), []byte(`
COPY global-junkfile /var/tmp/global-junkfile-`+item+`
RUN touch /var/tmp/`+"added-by-"+item+"-global-pre.txt"))
		assert.NoError(err)
		err = fileutil.TemplateStringToFile("global-context-file", nil, filepath.Join(globalconfig.GetGlobalDdevDir(), item+"-build", "global-junkfile"))
		assert.NoError(err)
	}

	// Make sure that DDEV_PHP_VERSION gets into the web build
	// and that TARGETARCH and friends are working
	err = ddevapp.WriteImageDockerfile(app.GetConfigPath("web-build/Dockerfile.ddev-php-version"), []byte(`
RUN touch /var/tmp/running-php-${DDEV_PHP_VERSION}
RUN mkdir -p "/var/tmp/my-arch-info-is-${TARGETOS}-${TARGETARCH}-${TARGETPLATFORM}"
`))
	require.NoError(t, err)

	// Make sure that the GitHub token gets into the web build as the github_token secret,
	// with the random value keeping a cached layer from passing
	t.Setenv("DDEV_GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	githubToken := util.RandString(16)
	t.Setenv("GITHUB_TOKEN", githubToken)
	err = ddevapp.WriteImageDockerfile(app.GetConfigPath("web-build/Dockerfile.github-token"), []byte(`
RUN --mount=type=secret,id=github_token echo `+util.RandString(16)+` && cat /run/secrets/github_token >/var/tmp/github-token
`))
	require.NoError(t, err)

	// Make sure that TARGETARCH and friends working on db container
	err = ddevapp.WriteImageDockerfile(app.GetConfigPath("db-build/Dockerfile.targets"), []byte(`
RUN mkdir -p "/var/tmp/my-arch-info-is-${TARGETOS}-${TARGETARCH}-${TARGETPLATFORM}"
`))
	require.NoError(t, err)

	// Start and make sure that the packages don't exist already
	err = app.Start()
	require.NoError(t, err)

	// Make sure that the expected in-container file has been created
	for _, item := range []string{"web", "db"} {
		assert.FileExists(app.GetConfigPath("." + item + "imageBuild/Dockerfile"))
		// Example files should not be copied
		assert.NoFileExists(app.GetConfigPath("." + item + "imageBuild/Dockerfile.example"))
		assert.NoFileExists(app.GetConfigPath("." + item + "imageBuild/pre.Dockerfile.example"))
		assert.NoFileExists(app.GetConfigPath("." + item + "imageBuild/README.txt"))

		// Context files should be copied
		assert.FileExists(app.GetConfigPath("." + item + "imageBuild/junkfile"))
		assert.FileExists(app.GetConfigPath("." + item + "imageBuild/customDir/junkfile2"))
		_, _, err = app.Exec(&ddevapp.ExecOpts{
			Service: item,
			Cmd:     "ls /junkfile && ls /customDir/junkfile2",
		})
		assert.NoError(err)

		_, _, err = app.Exec(&ddevapp.ExecOpts{
			Service: item,
			Cmd:     "ls /var/tmp/added-by-" + item + ".txt >/dev/null",
		})
		assert.NoError(err)

		// Dockerfiles should not be copied
		assert.NoFileExists(app.GetConfigPath("." + item + "imageBuild/Dockerfile.test1"))
		_, _, err = app.Exec(&ddevapp.ExecOpts{
			Service: item,
			Cmd:     "ls /var/tmp/added-by-" + item + "-test1.txt >/dev/null",
		})
		assert.NoError(err)

		// Dockerfiles should not be copied
		assert.NoFileExists(app.GetConfigPath("." + item + "imageBuild/Dockerfile.test2"))
		_, _, err = app.Exec(&ddevapp.ExecOpts{
			Service: item,
			Cmd:     "ls /var/tmp/added-by-" + item + "-test2.txt >/dev/null",
		})
		assert.NoError(err)

		// Dockerfiles should not be copied
		assert.NoFileExists(app.GetConfigPath("." + item + "imageBuild/pre.Dockerfile"))
		_, _, err = app.Exec(&ddevapp.ExecOpts{
			Service: item,
			Cmd:     "ls /var/tmp/added-by-" + item + "-pre.txt >/dev/null",
		})
		assert.NoError(err)

		out, stderr, err := app.Exec(&ddevapp.ExecOpts{
			Service: item,
			Cmd:     fmt.Sprintf("ls -d /var/tmp/my-arch-info-is-%s-%s-%s/%s", "linux", runtime.GOARCH, "linux", runtime.GOARCH),
		})
		require.NoError(t, err, "out=%s stderr=%s", out, stderr)

		// Dockerfiles should not be copied
		assert.NoFileExists(app.GetConfigPath("." + item + "imageBuild/pre.Dockerfile.test4"))
		assert.NoFileExists(app.GetConfigPath("." + item + "imageBuild/Dockerfile.test4"))
		_, _, err = app.Exec(&ddevapp.ExecOpts{
			Service: item,
			Cmd:     "ls /var/tmp/added-by-" + item + "-test4.txt 2>/dev/null",
		})
		assert.Error(err)

		// Dockerfiles should not be copied
		assert.NoFileExists(app.GetConfigPath("." + item + "imageBuild/prepend.Dockerfile"))
		assert.NoFileExists(app.GetConfigPath("." + item + "imageBuild/prepend.Dockerfile.test5"))
		assert.NoFileExists(app.GetConfigPath("." + item + "imageBuild/Dockerfile.test5"))
		_, _, err = app.Exec(&ddevapp.ExecOpts{
			Service: item,
			Cmd:     "ls /var/tmp/added-by-busybox-" + item + "-stage.txt >/dev/null",
		})
		assert.NoError(err)
		_, _, err = app.Exec(&ddevapp.ExecOpts{
			Service: item,
			Cmd:     "ls /var/tmp/added-by-" + item + "-test5.txt >/dev/null",
		})
		assert.NoError(err)
		// stage-other.txt should not be present as it was only touched by the build stage,
		// but not copied on the final image
		_, _, err = app.Exec(&ddevapp.ExecOpts{
			Service: item,
			Cmd:     "ls /tmp/added-by-busybox-" + item + "-stage-other.txt 2>/dev/null",
		})
		assert.Error(err)

		// Global pre.Dockerfile and its context file should have been applied
		_, _, err = app.Exec(&ddevapp.ExecOpts{
			Service: item,
			Cmd:     "ls /var/tmp/added-by-" + item + "-global-pre.txt >/dev/null",
		})
		assert.NoError(err)
		_, _, err = app.Exec(&ddevapp.ExecOpts{
			Service: item,
			Cmd:     "ls /var/tmp/global-junkfile-" + item + " >/dev/null",
		})
		assert.NoError(err)
	}

	// Dockerfiles should not be copied
	assert.NoFileExists(app.GetConfigPath(".webimageBuild/Dockerfile.ddev-php-version"))
	assert.NoFileExists(app.GetConfigPath(".dbimageBuild/Dockerfile.targets"))

	_, _, err = app.Exec(&ddevapp.ExecOpts{
		Cmd: fmt.Sprintf("ls /var/tmp/running-php-%s >/dev/null", app.PHPVersion),
	})
	assert.NoError(err)

	out, stderr, err := app.Exec(&ddevapp.ExecOpts{
		Cmd: "cat /var/tmp/github-token",
	})
	require.NoError(t, err, "out=%s stderr=%s", out, stderr)
	require.Equal(t, githubToken, out)
}

// TestConfigLoadingOrder verifies that configs load in lexicographical order
// AFTER config.yaml
func TestConfigLoadingOrder(t *testing.T) {
	assert := asrt.New(t)
	pwd, _ := os.Getwd()

	projDir, err := filepath.Abs(testcommon.CreateTmpDir(t.Name()))
	require.NoError(t, err)

	err = fileutil.CopyDir("./testdata/TestConfigLoadingOrder/.ddev", filepath.Join(projDir, ".ddev"))
	require.NoError(t, err)

	app, err := ddevapp.NewApp(projDir, true)
	require.NoError(t, err)

	t.Cleanup(func() {
		err = os.Chdir(pwd)
		assert.NoError(err)
		err = app.Stop(true, false)
		assert.NoError(err)
		_ = os.RemoveAll(projDir)
	})
	err = os.Chdir(app.AppRoot)
	assert.NoError(err)
	_, err = app.ReadConfig(true)
	assert.NoError(err)
	assert.Equal("config.yaml", app.WebImage)

	matches, err := filepath.Glob(filepath.Join(projDir, ".ddev/linkedconfigs/config.*.y*ml"))
	assert.NoError(err)

	// First make sure that each possible item in .ddev/linkedconfigs can override by itself
	for _, item := range matches {
		linkedMatch := filepath.Join(app.AppConfDir(), filepath.Base(item))
		assert.NoError(err)
		err = os.Symlink(item, linkedMatch)
		assert.NoError(err)
		app, err = ddevapp.NewApp(app.AppRoot, true)
		assert.NoError(err)
		assert.Equal(filepath.Base(item), app.WebImage)
		err = os.Remove(linkedMatch)
		assert.NoError(err)
	}

	// Now make sure that the matches are in lexicographical order and each larger one can override the others
	orderedMatches := matches
	sort.Strings(orderedMatches)
	assert.Equal(matches, orderedMatches)

	for _, item := range matches {
		linkedMatch := filepath.Join(app.AppConfDir(), filepath.Base(item))
		assert.NoError(err)
		err = os.Symlink(item, linkedMatch)
		assert.NoError(err)
		app, err = ddevapp.NewApp(app.AppRoot, true)
		assert.Equal(filepath.Base(item), app.WebImage)
	}

	// Now we still have all those linked overrides, but do a NewApp() without allowing them
	// and verify that they don't get loaded
	app, err = ddevapp.NewApp(app.AppRoot, false)
	assert.NoError(err)
	assert.Equal("config.yaml", app.WebImage)
}

// TestPkgConfigDatabaseDBVersion tests config for database
func TestPkgConfigDatabaseDBVersion(t *testing.T) {
	assert := asrt.New(t)

	origDir, _ := os.Getwd()

	// Create a temporary directory and switch to it.
	tmpDir := testcommon.CreateTmpDir(t.Name())
	err := os.Chdir(tmpDir)
	require.NoError(t, err)

	_, _ = exec.RunHostCommand(DdevBin, "delete", "-Oy", t.Name())
	err = globalconfig.ReadGlobalConfig()
	require.NoError(t, err)

	app, err := ddevapp.NewApp(tmpDir, false)
	require.NoError(t, err)
	app.Name = t.Name()
	err = app.WriteConfig()
	require.NoError(t, err)

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		_ = os.RemoveAll(tmpDir)
		err = os.Chdir(origDir)
		assert.NoError(err)
	})
	dbVersions := nodeps.GetValidDatabaseVersions()
	for _, v := range dbVersions {
		parts := strings.Split(v, ":")
		require.True(t, len(parts) == 2)
		configFile := app.ConfigPath
		err = os.RemoveAll(configFile)
		assert.NoError(err)
		err = fileutil.AppendStringToFile(configFile, fmt.Sprintf("database:\n  type: %s\n  version: %s ", parts[0], parts[1]))
		err = app.LoadConfigYamlFile(configFile)
		assert.NoError(err)
		assert.Equal(parts[0], app.Database.Type)
		assert.Equal(parts[1], app.Database.Version)
	}
}

// TestDatabaseConfigUpgrade tests whether upgrade from mariadb_version/mysql_version
// to database format works correctly
func TestDatabaseConfigUpgrade(t *testing.T) {
	assert := asrt.New(t)

	origDir, _ := os.Getwd()

	// Create a temporary directory and switch to it.
	tmpDir := testcommon.CreateTmpDir(t.Name())
	err := os.Chdir(tmpDir)
	require.NoError(t, err)

	_, _ = exec.RunHostCommand(DdevBin, "delete", "-Oy", t.Name())
	err = globalconfig.ReadGlobalConfig()
	require.NoError(t, err)

	app, err := ddevapp.NewApp(tmpDir, false)
	require.NoError(t, err)
	app.Name = t.Name()
	err = app.WriteConfig()
	require.NoError(t, err)

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		_ = os.RemoveAll(tmpDir)
		err = os.Chdir(origDir)
		assert.NoError(err)
	})
	for _, v := range []string{"mariadb:10.5", "mysql:5.7"} {
		parts := strings.Split(v, ":")
		require.True(t, len(parts) == 2)
		configFile := app.ConfigPath
		err = os.RemoveAll(configFile)
		assert.NoError(err)
		err = fileutil.AppendStringToFile(configFile, fmt.Sprintf("name: %s\n%s_version: %s\n", t.Name(), parts[0], parts[1]))
		app, err := ddevapp.NewApp(tmpDir, false)
		require.NoError(t, err)
		assert.Equal(parts[0], app.Database.Type)
		assert.Equal(parts[1], app.Database.Version)
		assert.Empty(app.MySQLVersion)
		assert.Empty(app.MariaDBVersion)
	}
}

// TestConfigFunctionality tests to make sure that config values actually
// cause their desired effects
func TestConfigFunctionality(t *testing.T) {
	assert := asrt.New(t)

	if dockerutil.IsRancherDesktop() {
		t.Skip("Skipping on Rancher Desktop, host ports fail sometimes. On Windows 'Get \"http://127.0.0.1:19998/readme.html\": read tcp 127.0.0.1:59065->127.0.0.1:19998: wsarecv: An existing connection was forcibly closed by the remote host.'")
	}
	if nodeps.IsAppleSilicon() && dockerutil.IsDockerDesktop() && nodeps.IsEnvFalse("DDEV_RUN_TEST_ANYWAY") {
		t.Skip("Skipping on Docker Desktop/Apple Silicon to ignore problems with 'connection reset by peer'")
	}
	origDir, _ := os.Getwd()

	site := TestSites[0]

	app, err := ddevapp.NewApp(site.Dir, false)
	assert.NoError(err)
	err = os.Chdir(site.Dir)
	assert.NoError(err)

	origApp := *app
	t.Cleanup(func() {
		err = os.Chdir(origDir)
		assert.NoError(err)

		err = app.Stop(true, false)
		assert.NoError(err)

		err = origApp.WriteConfig()
		assert.NoError(err)
	})

	// Some projects keep the requested file in the files tarball.
	if site.FilesTarballURL != "" && len(app.GetUploadDirs()) > 0 {
		_, tarballPath, err := testcommon.GetCachedArchive(site.Name, "local-tarballs-files", "", site.FilesTarballURL)
		require.NoError(t, err)
		err = app.ImportFiles("", tarballPath, "")
		require.NoError(t, err)
	}

	hostHTTPPort := "19998"
	hostHTTPSPort := "19999"
	hostDBPort := "10099"

	app.HostWebserverPort = hostHTTPPort
	app.HostHTTPSPort = hostHTTPSPort
	app.HostDBPort = hostDBPort

	err = app.WriteConfig()
	require.NoError(t, err)
	err = app.Restart()
	require.NoError(t, err)

	require.Equal(t, hostHTTPPort, app.HostWebserverPort)
	require.Equal(t, hostHTTPSPort, app.HostHTTPSPort)

	safeURL := "http://127.0.0.1:" + hostHTTPPort + site.Safe200URIWithExpectation.URI
	testcommon.AssertLocalHTTPContent(t, safeURL, site.Safe200URIWithExpectation.Expect,
		testcommon.WithMessagef("safe URL should serve the expected static content"),
	)

	// This isn't very important, and is unusual
	// On some WSL2 systems (tb-wsldd-05) it works fine locally, can't work in buildkite.
	// On Windows (tb-win11-06) the cert reload race with Traefik causes intermittent failures.
	if !dockerutil.IsColima() && !nodeps.IsWSL2() && !nodeps.IsWindows() {
		safeURL = "https://127.0.0.1:" + hostHTTPSPort + site.Safe200URIWithExpectation.URI
		testcommon.AssertLocalHTTPContent(t, safeURL, site.Safe200URIWithExpectation.Expect,
			testcommon.WithMessagef("HTTPS safe URL should serve the expected static content"),
		)
	}

	// Make sure that the db port is configured
	out, err := exec.RunHostCommand("mysql", "-uroot", "-proot", "--database=db", "--host=127.0.0.1", "--port="+hostDBPort, "-e", "SHOW TABLES;")
	require.NoError(t, err, "failed host-side mysql command, output='%v'", out)
}

// TestConfigDefaultContainerTimeout verifies that `default_container_timeout` works
// properly
func TestConfigDefaultContainerTimeout(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	if dockerutil.IsLima() {
		t.Skip("Skipping on Lima, unknown why non-writeable filesystem error")
	}
	origDir, _ := os.Getwd()
	site := TestSites[0]
	_ = os.Chdir(site.Dir)
	app, err := ddevapp.NewApp("", true)
	require.NoError(t, err)
	app.DefaultContainerTimeout = nodeps.DefaultDefaultContainerTimeout
	defaultTimeoutInt, _ := strconv.Atoi(nodeps.DefaultDefaultContainerTimeout)
	tName := t.Name()

	t.Cleanup(func() {
		app.DefaultContainerTimeout = nodeps.DefaultDefaultContainerTimeout
		_ = app.WriteConfig()
		_ = app.Stop(true, false)
		_ = os.RemoveAll(app.GetConfigPath("docker-compose." + tName + ".yaml"))
		_ = os.RemoveAll(app.GetConfigPath("db_snapshots"))
		_ = os.Chdir(origDir)
	})

	simpleWaitTimeMatrix := []struct {
		description string
		maxWaitTime int
		expectation int
	}{
		{"nospec", defaultTimeoutInt, defaultTimeoutInt},
		{"nospec", 30, 30},
		{"nohealthcheck", defaultTimeoutInt, defaultTimeoutInt},
		{"nohealthcheck", 1200, 1200},
		{"longtimeout", defaultTimeoutInt, defaultTimeoutInt},
		{"longtimeout", 1200, 1200},
		{"withshortstartperiod", defaultTimeoutInt, defaultTimeoutInt},
		{"withshortstartperiod", 1200, 1200},
		{"withlongstartperiod", defaultTimeoutInt, 1350},
		{"withlongstartperiod", 1200, 1350},
		{"intervalset", defaultTimeoutInt, 135},
		{"intervalset", 1200, 1200},
		{"intervalandretriesset", defaultTimeoutInt, 660},
		{"intervalandretriesset", 1200, 1200},
	}

	for _, tc := range simpleWaitTimeMatrix {
		t.Run(tc.description, func(t *testing.T) {
			app.DefaultContainerTimeout = strconv.Itoa(tc.maxWaitTime)
			_ = app.DockerEnv()
			dockerComposeSource := filepath.Join(origDir, "testdata", tName, fmt.Sprintf("docker-compose.%s.yaml", tc.description))
			dockerComposeTarget := app.GetConfigPath("docker-compose." + tName + ".yaml")
			err = copy2.Copy(dockerComposeSource, dockerComposeTarget, copy2.Options{})
			require.NoError(t, err)
			err = app.WriteDockerComposeYAML()
			require.NoError(t, err)
			maxWaitTime := app.GetMaxContainerWaitTime()
			require.Equal(t, tc.expectation, maxWaitTime, "for tc=%v expected maxWaitTime to be %v but it was %v", tc, tc.expectation, maxWaitTime)
		})
	}

	// Try snapshot restore with and without increased wait time
	// Inspect db container start_period
	// Inspect output of snapshot restore
	_ = os.RemoveAll(app.GetConfigPath("docker-compose." + tName + ".yaml"))
	for _, maxWaitTime := range []string{nodeps.DefaultDefaultContainerTimeout, "850"} {
		app.DefaultContainerTimeout = maxWaitTime
		_ = app.DockerEnv()
		err = app.WriteConfig()
		require.NoError(t, err)
		err = app.Restart()
		require.NoError(t, err)

		// Inspect db container for correct healthcheck
		c, err := dockerutil.InspectContainer(ddevapp.GetContainerName(app, "db"))
		require.NoError(t, err)
		require.NotEqual(t, container.InspectResponse{}, c)
		expectedWaitTime, _ := strconv.Atoi(maxWaitTime)
		require.Equal(t, expectedWaitTime, int(c.Config.Healthcheck.StartPeriod.Seconds()), "db container healthcheck should have been %v with default_container_timeout set to %v", maxWaitTime, app.DefaultContainerTimeout)
		_, err = app.Snapshot(t.Name()+maxWaitTime, false)
		require.NoError(t, err)
		err = app.RestoreSnapshot(t.Name()+maxWaitTime, false)
		require.NoError(t, err)

		// Inspect container that results from snapshot restore
		c, err = dockerutil.InspectContainer(ddevapp.GetContainerName(app, "db"))
		require.NoError(t, err)
		require.NotEqual(t, container.InspectResponse{}, c)
		expectedWaitTime = ddevapp.SnapshotRestoreDefaultWaitTime
		// If the maxWaitTime was set to greater than the expected 600/SnapshotRestoreDefaultWaitTime
		// (which is set in the snapshot restore code) then use the maxWaitTime value
		if maxWaitTimeInt, _ := strconv.Atoi(maxWaitTime); maxWaitTimeInt > expectedWaitTime {
			expectedWaitTime = maxWaitTimeInt
		}
		require.Equal(t, expectedWaitTime, int(c.Config.Healthcheck.StartPeriod.Seconds()), "db container healthcheck should have been %v with default_container_timeout set to %v", maxWaitTime, app.DefaultContainerTimeout)
	}
}

// TestLogStderrShownOnStart verifies that warnings captured by log-stderr.sh during
// the image build are shown to the user on `ddev start`
func TestLogStderrShownOnStart(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	origDir, _ := os.Getwd()
	site := TestSites[0]
	err := os.Chdir(site.Dir)
	require.NoError(t, err)

	app, err := ddevapp.NewApp(site.Dir, true)
	require.NoError(t, err)

	webBuildDir := app.GetConfigPath("web-build")
	dockerfileFoobar := filepath.Join(webBuildDir, "Dockerfile.foobar")

	t.Cleanup(func() {
		_ = os.RemoveAll(dockerfileFoobar)
		_ = app.Stop(true, false)
		_ = os.Chdir(origDir)
	})

	// A failing command run through log-stderr.sh produces a build warning.
	// `|| true` keeps the build itself successful.
	err = os.MkdirAll(webBuildDir, 0755)
	require.NoError(t, err)
	err = os.WriteFile(dockerfileFoobar, []byte("RUN log-stderr.sh foobar || true\n"), 0644)
	require.NoError(t, err)

	captureErr := util.CaptureUserErr()
	startErr := app.Start()
	warnings := captureErr()
	require.NoError(t, startErr)

	// The warning from the failed `foobar` command must be shown to the user,
	// along with the trailing "not installed properly" summary.
	require.Contains(t, warnings, "foobar", "expected the failed 'foobar' command warning")
	require.Contains(t, warnings, "failed with exit code", "expected the log-stderr.sh failure header")
	require.Contains(t, warnings, "were not installed properly", "expected the trailing summary warning")
}
