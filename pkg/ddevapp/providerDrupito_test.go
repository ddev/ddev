package ddevapp_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

const drupitoAPIURL = "https://app.drupito.com/api/v1/sites/" + drupitoTestSite

// The push waits for Drupito to check each backup but gives up quietly after ten minutes,
// so the test allows a slow queue some more time.
const drupitoPushTimeout = 20 * time.Minute
const drupitoPushPollInterval = 20 * time.Second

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

// TestDrupitoPush ensures a push ends up as a database and a files backup on Drupito.
// A push only adds backups to the site, so the test downloads them to check their contents.
func TestDrupitoPush(t *testing.T) {
	token := os.Getenv("DDEV_DRUPITO_API_TOKEN")
	if token == "" {
		t.Skipf("No DDEV_DRUPITO_API_TOKEN env var has been set. Skipping %v", t.Name())
	}

	app, provider := setupDrupitoProject(t, token, "push")

	startTime := time.Now()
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

	requireDrupitoBackup(t, token, "db", startTime, func(data []byte) bool {
		sql, err := gunzipDrupitoBackup(data)
		require.NoError(t, err)
		return bytes.Contains(sql, []byte(t.Name())) && bytes.Contains(sql, []byte(tval))
	})
	requireDrupitoBackup(t, token, "files", startTime, func(data []byte) bool {
		content, found := readDrupitoArchiveFile(t, data, "public-files/"+tval+".txt")
		return found && content == tval
	})
}

type drupitoBackup struct {
	ID          int    `json:"id"`
	Status      string `json:"status"`
	Environment string `json:"environment"`
	CreatedAt   int64  `json:"created_at"`
	UploadID    string `json:"upload_id"`
}

// requireDrupitoBackup waits for a stored upload of the given type whose contents satisfy
// match. DDEV shows a provider's output only on failure, so the push's upload ID is unknown
// here and the upload is recognized by its age and contents.
func requireDrupitoBackup(t *testing.T, token string, backupType string, since time.Time, match func(data []byte) bool) {
	// created_at comes from Drupito's clock, so allow for some skew.
	earliest := since.Add(-5 * time.Minute).Unix()
	checked := map[int]bool{}
	deadline := time.Now().Add(drupitoPushTimeout)

	for {
		var list struct {
			Backups []drupitoBackup `json:"backups"`
		}
		drupitoAPIRequest(t, token, http.MethodGet, "/backups?environment=any&status=any&limit=50&type="+backupType, &list)

		for _, backup := range list.Backups {
			// Uploads that are still pending are looked at again on the next poll.
			if backup.UploadID == "" || backup.Status != "stored" || backup.CreatedAt < earliest || checked[backup.ID] {
				continue
			}
			require.Equal(t, "external", backup.Environment)
			checked[backup.ID] = true

			var link struct {
				Download struct {
					URL string `json:"url"`
				} `json:"download"`
				Sha256 string `json:"sha256"`
			}
			drupitoAPIRequest(t, token, http.MethodPost, fmt.Sprintf("/backups/%d/download", backup.ID), &link)
			data := downloadDrupitoBackup(t, link.Download.URL)
			sum := sha256.Sum256(data)
			require.Equal(t, link.Sha256, hex.EncodeToString(sum[:]), "sha256 of downloaded %s backup %d", backupType, backup.ID)

			if match(data) {
				t.Logf("Found stored %s backup %d (upload %s) after %s", backupType, backup.ID, backup.UploadID, time.Since(since).Round(time.Second))
				return
			}
		}

		require.True(t, time.Now().Before(deadline), "no pushed %s backup with the expected contents appeared on Drupito within %s", backupType, drupitoPushTimeout)
		time.Sleep(drupitoPushPollInterval)
	}
}

// drupitoAPIRequest calls the Drupito API for the test site and decodes the JSON response into result.
func drupitoAPIRequest(t *testing.T, token string, method string, apiPath string, result any) {
	req, err := http.NewRequest(method, drupitoAPIURL+apiPath, nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Contains(t, []int{http.StatusOK, http.StatusCreated}, resp.StatusCode, "%s %s returned %s", method, apiPath, string(body))
	err = json.Unmarshal(body, result)
	require.NoError(t, err, "%s %s returned %s", method, apiPath, string(body))
}

func downloadDrupitoBackup(t *testing.T, url string) []byte {
	resp, err := http.Get(url)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	require.Equal(t, http.StatusOK, resp.StatusCode)
	data, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return data
}

func gunzipDrupitoBackup(data []byte) ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(reader)
}

// readDrupitoArchiveFile returns the contents of one file in a gzipped tar archive.
func readDrupitoArchiveFile(t *testing.T, data []byte, name string) (string, bool) {
	unzipped, err := gunzipDrupitoBackup(data)
	require.NoError(t, err)

	archive := tar.NewReader(bytes.NewReader(unzipped))
	for {
		header, err := archive.Next()
		if err == io.EOF {
			return "", false
		}
		require.NoError(t, err)
		if strings.TrimPrefix(header.Name, "./") == name {
			content, err := io.ReadAll(archive)
			require.NoError(t, err)
			return string(content), true
		}
	}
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
