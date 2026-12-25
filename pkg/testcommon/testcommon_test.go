package testcommon

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/testsetup"
	asrt "github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var DdevBin = "ddev"

func init() {
	globalconfig.EnsureGlobalConfig()
}

func ensureDdevBin() {
	if DdevBin == "ddev" {
		DdevBin = testsetup.MustResolveDdevBinary()
	}
}

var TestSites = []TestSite{
	{
		SourceURL:                     "https://wordpress.org/wordpress-5.8.2.tar.gz",
		ArchiveInternalExtractionPath: "wordpress/",
		FilesTarballURL:               "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/wordpress5.8.2_files.tar.gz",
		DBTarURL:                      "https://github.com/ddev/ddev_test_tarballs/releases/download/v1.1/wordpress5.8.2_db.sql.tar.gz",
		Docroot:                       "",
		Type:                          nodeps.AppTypeWordPress,
		Safe200URIWithExpectation:     URIWithExpect{URI: "/readme.html", Expect: "Welcome. WordPress is a very special project to me."},
		DynamicURI:                    URIWithExpect{URI: "/", Expect: "this post has a photo"},
		FilesImageURI:                 "/wp-content/uploads/2021/12/DSCF0436-randy-and-nancy-with-traditional-wedding-out-fit-2048x1536.jpg",
		Name:                          "TestCmdWordpress",
		HTTPProbeURI:                  "wp-admin/setup-config.php",
	},
}

// TestCreateTmpDir tests the ability to create a temporary directory.
func TestCreateTmpDir(t *testing.T) {
	assert := asrt.New(t)

	// Create a temporary directory and ensure it exists.
	testDir := CreateTmpDir("TestCreateTmpDir")
	dirStat, err := os.Stat(testDir)
	assert.NoError(err, "There is no error when getting directory details")
	assert.True(dirStat.IsDir(), "Temp Directory created and exists")

	// Clean up temporary directory and ensure it no longer exists.
	CleanupDir(testDir)
	_, err = os.Stat(testDir)
	assert.Error(err, "Could not stat temporary directory")
	if err != nil {
		assert.True(os.IsNotExist(err), "Error is of type IsNotExists")
	}
}

// TestValidTestSite tests the TestSite struct behavior in the case of a valid configuration.
func TestValidTestSite(t *testing.T) {
	assert := asrt.New(t)
	ensureDdevBin()
	origDir, _ := os.Getwd()

	// It's not ideal to copy/paste this archive around, but we don't actually care about the contents
	// of the archive for this test, only that it exists and can be extracted. This should (knock on wood)
	//not need to be updated over time.
	site := TestSites[0]

	// If running this with GOTEST_SHORT we have to create the directory, tarball etc.
	site.Name = t.Name()
	_, _ = exec.RunCommand(DdevBin, []string{"stop", "-RO", site.Name})

	t.Cleanup(func() {
		_ = os.Chdir(origDir)
		_, err := exec.RunCommand(DdevBin, []string{"delete", "-Oy", site.Name})
		assert.NoError(err)
		site.Cleanup()
		_, err = os.Stat(site.Dir)
		assert.Error(err, "Could not stat temporary directory after cleanup")
	})
	err := site.Prepare()
	require.NoError(t, err, "Prepare() failed on TestSite.Prepare() site=%s, err=%v", site.Name, err)

	docroot := filepath.Join(site.Dir, site.Docroot)
	dirStat, err := os.Stat(docroot)
	assert.NoError(err, "Docroot exists after prepare()")
	if err != nil {
		t.Fatalf("Directory did not exist after prepare(): %s", docroot)
	}
	assert.True(dirStat.IsDir(), "Docroot is a directory")

	err = os.Chdir(site.Dir)
	require.NoError(t, err)

	currentDir, _ := os.Getwd()

	assert.Equal(currentDir, site.Dir)
}

// TestGetCachedArchive tests download and extraction of archives for test sites
// to testcache directory.
func TestGetCachedArchive(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("not an archive\n"))
	}))
	t.Cleanup(ts.Close)
	sourceURL := ts.URL + "/not-an-archive"
	exPath, archPath, err := GetCachedArchive("TestInvalidArchive", "test", "", sourceURL)
	require.Error(t, err)
	if err != nil {
		require.Contains(t, err.Error(), fmt.Sprintf("archive extraction of %s failed", archPath))
	}

	err = os.RemoveAll(exPath)
	require.NoError(t, err)

	err = os.RemoveAll(archPath)
	require.NoError(t, err)

	sourceURL = "http://invalid_domain/somefilethatdoesnotexists"
	exPath, archPath, err = GetCachedArchive("TestInvalidDownloadURL", "test", "", sourceURL)
	require.Error(t, err)
	require.Contains(t, err.Error(), fmt.Sprintf("failed to download url=%s into %s", sourceURL, archPath))

	err = os.RemoveAll(exPath)
	require.NoError(t, err)

	err = os.RemoveAll(archPath)
	require.NoError(t, err)
}

// TestPretestAndEnv tests that the testsite PretestCmd works along with WebEvironment
func TestPretestAndEnv(t *testing.T) {
	if dockerutil.IsPodmanRootlessmacOS() {
		t.Skip("Skipping: macOS podman rootless cannot bind privileged ports 80/443")
	}
	assert := asrt.New(t)
	ensureDdevBin()

	origDir, err := os.Getwd()
	require.NoError(t, err)
	site := TestSites[0]
	site.Name = t.Name()

	_, _ = exec.RunCommand(DdevBin, []string{"delete", "-Oy", site.Name})

	site.WebEnvironment = []string{"SOMEVAR=somevar"}
	site.PretestCmd = fmt.Sprintf("touch /var/tmp/%s", t.Name())
	err = site.Prepare()
	require.NoError(t, err, "Prepare() failed on TestSite.Prepare() site=%s, err=%v", site.Name, err)

	err = os.Chdir(site.Dir)
	require.NoError(t, err)

	app := &ddevapp.DdevApp{}
	err = app.Init(site.Dir)
	assert.NoError(err)

	t.Cleanup(func() {
		site.WebEnvironment = []string{}
		site.PretestCmd = ""

		err = app.Stop(true, false)
		assert.NoError(err)
		_ = globalconfig.RemoveProjectInfo(site.Name)
		err = os.Chdir(origDir)
		assert.NoError(err)
	})

	if nodeps.IsWindows() && app.IsMutagenEnabled() {
		// We can't replace mutagen.exe on windows if anything has been using it
		ddevapp.PowerOff()
		err = ddevapp.MutagenReset(app)
		require.NoError(t, err)
		time.Sleep(1000 * time.Millisecond)
	}

	err = app.Start()
	require.NoError(t, err)
	somevar, _, err := app.Exec(&ddevapp.ExecOpts{
		Cmd: "printf ${SOMEVAR}",
	})
	require.NoError(t, err)
	require.Equal(t, "somevar", somevar, "did not find env var SOMEVAR=somevar; output=%s", somevar)

	out, _, err := app.Exec(&ddevapp.ExecOpts{
		Cmd: fmt.Sprintf("ls -l /var/tmp/%s", t.Name()),
	})
	require.NoError(t, err, "Error testing for existence of /var/tmp/%s; output=%s", t.Name(), out)
}
