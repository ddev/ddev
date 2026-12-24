package ddevapp_test

import (
	"os"
	"strings"
	"testing"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/testcommon"
	asrt "github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestComposer does trivial tests of the DDEV Composer command
// More tests are found in the cmd package
func TestComposer(t *testing.T) {
	assert := asrt.New(t)
	app := &ddevapp.DdevApp{}
	origDir, _ := os.Getwd()

	// Use drupal12 only for this test, need a little Composer action
	site := FullTestSites[22]
	// If running this with GOTEST_SHORT we have to create the directory, tarball etc.
	if site.Dir == "" || !fileutil.FileExists(site.Dir) {
		app := &ddevapp.DdevApp{Name: site.Name}
		_ = app.Stop(true, false)
		_ = globalconfig.RemoveProjectInfo(site.Name)

		err := site.Prepare()
		require.NoError(t, err)
		t.Cleanup(func() {
			err = app.Stop(true, false)
			assert.NoError(err)
			err := os.Chdir(origDir)
			assert.NoError(err)
			_ = os.RemoveAll(app.AppRoot)
		})
	}

	_ = os.Chdir(site.Dir)

	testcommon.ClearDockerEnv()
	err := app.Init(site.Dir)
	assert.NoError(err)
	app.Hooks = map[string][]ddevapp.YAMLTask{"post-composer": {{"exec-host": "touch hello-post-composer-" + app.Name}}, "pre-composer": {{"exec-host": "touch hello-pre-composer-" + app.Name}}}
	// Make sure we get rid of this for other uses

	t.Cleanup(func() {
		err = os.Chdir(origDir)
		assert.NoError(err)
		app.Hooks = nil
		app.ComposerVersion = ""
		_ = app.WriteConfig()
		_ = app.Stop(true, false)
	})

	err = app.Start()
	require.NoError(t, err)

	// Make sure to remove the var-dump-server to start; composer install should replace it.
	_ = os.RemoveAll("vendor/bin/var-dump-server")

	err = app.MutagenSyncFlush()
	assert.NoError(err)

	_, _, err = app.Composer([]string{"config", "--no-plugins", "allow-plugins", "true"})
	require.NoError(t, err)
	_, _, err = app.Composer([]string{"install", "--no-progress", "--no-interaction"})
	require.NoError(t, err)
	err = app.MutagenSyncFlush()
	require.NoError(t, err)

	out, _, err := app.Exec(&ddevapp.ExecOpts{
		Cmd: "ls -l vendor/bin/var-dump-server | awk '{print $1}'",
	})
	assert.NoError(err)
	assert.True(strings.HasPrefix(out, "lrwx") || strings.HasPrefix(out, "-rwx"), "perms of var-dump-server should be 'lrwx' or '-rwx', got '%s' instead", out)

	_, _, err = app.Exec(&ddevapp.ExecOpts{
		Cmd: "vendor/bin/var-dump-server -h",
	})
	assert.NoError(err)

	assert.FileExists("hello-pre-composer-" + app.Name)
	assert.FileExists("hello-post-composer-" + app.Name)
	err = os.Remove("hello-pre-composer-" + app.Name)
	assert.NoError(err)
	err = os.Remove("hello-post-composer-" + app.Name)
	assert.NoError(err)
}

// TestComposerVersion tests to make sure that composer_version setting
// works correctly
func TestComposerVersion(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	assert := asrt.New(t)

	testDir := testcommon.CreateTmpDir(t.Name())

	origDir, _ := os.Getwd()
	err := os.Chdir(testDir)
	assert.NoError(err)

	app, err := ddevapp.NewApp(testDir, false)
	assert.NoError(err)

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.Chdir(origDir)
		assert.NoError(err)
		// Mutagen can compete with removal, so go ahead and ignore result
		_ = os.RemoveAll(testDir)
	})

	_ = app.Stop(true, false)
	app.Name = t.Name()
	err = app.WriteConfig()
	require.NoError(t, err)

	// Make sure base version (default) is Composer v2
	err = app.Start()
	require.NoError(t, err)
	stdout, _, err := app.Exec(&ddevapp.ExecOpts{Cmd: "composer --version"})
	assert.NoError(err)
	assert.True(strings.HasPrefix(stdout, "Composer 2") || strings.HasPrefix(stdout, "Composer version 2"), "Composer version not the expected Composer 2: %v", stdout)

	// With version "1" we should get Composer v2.2 LTS
	// See https://blog.packagist.com/shutting-down-packagist-org-support-for-composer-1-x/
	app.ComposerVersion = "1"
	err = app.Restart()
	require.NoError(t, err)
	stdout, _, err = app.Exec(&ddevapp.ExecOpts{Cmd: "composer --version"})
	assert.NoError(err)
	assert.Contains(stdout, "Composer version 2.2")

	// With version "1.10.25" we should also get Composer v2.2 LTS.
	app.ComposerVersion = "1.10.25"
	err = app.Restart()
	require.NoError(t, err)
	stdout, _, err = app.Exec(&ddevapp.ExecOpts{Cmd: "composer --version"})
	assert.NoError(err)
	assert.Contains(stdout, "Composer version 2.2")

	// With version "2" we should be back to latest v2
	app.ComposerVersion = "2"
	err = app.Restart()
	require.NoError(t, err)
	stdout, _, err = app.Exec(&ddevapp.ExecOpts{Cmd: "composer --version"})
	assert.NoError(err)
	assert.True(strings.HasPrefix(stdout, "Composer 2") || strings.HasPrefix(stdout, "Composer version 2"), "Composer version doesn't start with the expected value: %v", stdout)

	// With explicit version, we should get that version
	app.ComposerVersion = "2.0.1"
	err = app.Restart()
	require.NoError(t, err)
	stdout, _, err = app.Exec(&ddevapp.ExecOpts{Cmd: "composer --version"})
	assert.NoError(err)
	assert.Contains(stdout, "Composer version "+app.ComposerVersion)
}
