package ddevapp_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/testcommon"
	"github.com/stretchr/testify/require"
)

/**
 * These tests rely on an external test account. To run them, set the environment
 * variable DDEV_DRUPITO_API_TOKEN to a Drupito API token that can use the site
 * named below. Without it the tests are skipped.
 *
 * The site's newest live backup must hold the node title and the file below.
 */

const drupitoTestSite = "ddev_never_delete"
const drupitoPullTestEnvironment = "live"
const drupitoPullExpectedTitle = "drupito test node for automated tests [do not rename]"
const drupitoPullExpectedFile = "2026-12/NEDCAMP.png"

// Note that these tests won't run with GitHub actions on a forked PR.
// This is a security feature, but means that PRs intended to test this
// must be done in the DDEV repo.

// TestDrupitoPull ensures we can pull the newest backups of a Drupito site.
func TestDrupitoPull(t *testing.T) {
	token := os.Getenv("DDEV_DRUPITO_API_TOKEN")
	if token == "" {
		t.Skipf("No DDEV_DRUPITO_API_TOKEN env var has been set. Skipping %v", t.Name())
	}

	app, provider := setupDrupitoProject(t, token, "pull")

	err := app.Start()
	require.NoError(t, err)

	require.Equal(t, drupitoTestSite+"."+drupitoPullTestEnvironment, provider.GetInfo())

	err = app.Pull(provider, false, false, false)
	require.NoError(t, err)

	require.FileExists(t, filepath.Join(app.GetHostUploadDirFullPath(), filepath.FromSlash(drupitoPullExpectedFile)))
	out, err := exec.RunHostCommand("bash", "-c", fmt.Sprintf(`echo 'select COUNT(*) from node_field_data where title="%s";' | %s mysql -N`, drupitoPullExpectedTitle, DdevBin))
	require.NoError(t, err, "failed to run mysql command, out=%v", out)
	require.Equal(t, "1", strings.TrimSpace(out))

	requireDrupitoHooksRan(t, app, "pull")
}

// TestDrupitoPush ensures Drupito accepts a database and a files backup.
// A push only adds backups to the site, so there is no environment to read back from.
func TestDrupitoPush(t *testing.T) {
	token := os.Getenv("DDEV_DRUPITO_API_TOKEN")
	if token == "" {
		t.Skipf("No DDEV_DRUPITO_API_TOKEN env var has been set. Skipping %v", t.Name())
	}

	app, provider := setupDrupitoProject(t, token, "push")

	tval := nodeps.RandomString(10)
	err := os.WriteFile(filepath.Join(app.GetHostUploadDirFullPath(), tval+".txt"), []byte(tval), 0644)
	require.NoError(t, err)

	err = app.Start()
	require.NoError(t, err)

	require.Equal(t, drupitoTestSite+".live", provider.GetInfo())

	// The pushed dump must not be empty, so give the database one table.
	_, _, err = app.Exec(&ddevapp.ExecOpts{
		Cmd: fmt.Sprintf(`%s -e 'CREATE TABLE IF NOT EXISTS %s ( title VARCHAR(255) NOT NULL ); INSERT INTO %s VALUES("%s");'`, app.GetDBClientCommand(), t.Name(), t.Name(), tval),
	})
	require.NoError(t, err)

	err = app.Push(provider, false, false)
	require.NoError(t, err)

	requireDrupitoHooksRan(t, app, "push")
}

// setupDrupitoProject creates an empty Drupal 11 project configured for the Drupito
// test site, with pre- and post-hooks for the given action ("pull" or "push").
func setupDrupitoProject(t *testing.T, token string, action string) (*ddevapp.DdevApp, *ddevapp.Provider) {
	origDir, _ := os.Getwd()

	webEnvSave := globalconfig.DdevGlobalConfig.WebEnvironment
	globalconfig.DdevGlobalConfig.WebEnvironment = []string{"DRUPITO_API_TOKEN=" + token}
	err := globalconfig.WriteGlobalConfig(globalconfig.DdevGlobalConfig)
	require.NoError(t, err)

	siteDir := testcommon.CreateTmpDir(t.Name())
	err = os.MkdirAll(filepath.Join(siteDir, "web", "sites", "default", "files"), 0777)
	require.NoError(t, err)
	err = os.Chdir(siteDir)
	require.NoError(t, err)

	app, err := ddevapp.NewApp(siteDir, true)
	require.NoError(t, err)

	t.Cleanup(func() {
		err = app.Stop(true, false)
		require.NoError(t, err)

		globalconfig.DdevGlobalConfig.WebEnvironment = webEnvSave
		err = globalconfig.WriteGlobalConfig(globalconfig.DdevGlobalConfig)
		require.NoError(t, err)

		_ = os.Chdir(origDir)
		_ = os.RemoveAll(siteDir)
	})

	app.Name = t.Name()
	app.Type = nodeps.AppTypeDrupal11
	app.Docroot = "web"
	app.Hooks = map[string][]ddevapp.YAMLTask{
		"pre-" + action:  {{"exec-host": "touch hello-pre-" + action + "-" + app.Name}},
		"post-" + action: {{"exec-host": "touch hello-post-" + action + "-" + app.Name}},
	}
	app.WebEnvironment = append(app.WebEnvironment, "DRUPITO_SITE="+drupitoTestSite)

	_ = app.Stop(true, false)

	err = app.WriteConfig()
	require.NoError(t, err)

	testcommon.ClearDockerEnv()

	err = ddevapp.PopulateExamplesCommandsHomeadditions(app.Name)
	require.NoError(t, err)

	provider, err := app.GetProvider("drupito")
	require.NoError(t, err)

	return app, provider
}

// requireDrupitoHooksRan checks that the pre- and post-hooks for the action left their marker files.
func requireDrupitoHooksRan(t *testing.T, app *ddevapp.DdevApp, action string) {
	err := app.MutagenSyncFlush()
	require.NoError(t, err)
	for _, stage := range []string{"pre", "post"} {
		marker := filepath.Join(app.AppRoot, "hello-"+stage+"-"+action+"-"+app.Name)
		require.FileExists(t, marker)
		err = os.Remove(marker)
		require.NoError(t, err)
	}
}
