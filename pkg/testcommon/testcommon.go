package testcommon

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"

	"github.com/ddev/ddev/pkg/archive"
	"github.com/ddev/ddev/pkg/config/types"
	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/output"
	"github.com/ddev/ddev/pkg/util"
	copy2 "github.com/otiai10/copy"
	"github.com/stretchr/testify/require"
)

// URIWithExpect pairs a URI like "/readme.html" with some substring content "should be found in URI"
type URIWithExpect struct {
	URI    string
	Expect string
}

// TestSite describes a site for testing, with name, URL of tarball, and optional dir.
type TestSite struct {
	// Name is the generic name of the site, and is used as the default dir.
	Name string
	// Provide ability to disable
	Disable bool
	// SourceURL is the URL of the source code tarball to be used for building the site.
	SourceURL string
	// ArchiveExtractionPath is the relative path within the tarball which should be extracted, ending with /
	ArchiveInternalExtractionPath string
	// FullSiteTarballURL is the URL of the tarball of a full site archive used for testing import.
	FullSiteTarballURL string
	// FilesTarballURL is the URL of the tarball of file uploads used for testing file import.
	FilesTarballURL string
	// FilesZipballURL is the URL of the zipball of file uploads used for testing file import.
	FilesZipballURL string
	// DBTarURL is the URL of the database dump tarball used for testing database import.
	DBTarURL string
	// DBZipURL is the URL of an optional zip-style db dump.
	DBZipURL string
	// Dir is the rooted full path of the test site
	Dir string
	// HTTPProbeURI is the URI that can be probed to look for a working web container
	HTTPProbeURI string
	// WebEnvironment is strings that will be used in web_environment
	WebEnvironment []string
	// WebserverType if needed (apache-fpm, generic)
	WebserverType string
	// PretestCmd will be executed in web-entrypoint.d script before
	// daemons are started inside the web container
	PretestCmd string
	// Docroot is the subdirectory within the site that is the root/index.php
	Docroot string
	// Type is the type of application. This can be specified when a config file is not present
	// for a test site.
	Type string
	// Safe200URIWithExpectation provides a static URI with contents that it can be expected to contain.
	Safe200URIWithExpectation URIWithExpect
	// DynamicURI provides a dynamic (after db load) URI with contents we can expect.
	DynamicURI URIWithExpect
	// UploadDirs overrides the dirs used for upload_dirs
	UploadDirs []string
	// FilesImageURI is URI to a file loaded by import-files that is a jpg.
	FilesImageURI string
	// FullSiteArchiveExtPath is the path that should be extracted from inside an archive when
	// importing the files from a full site archive
	FullSiteArchiveExtPath string
}

// Prepare downloads and extracts a site codebase to a temporary directory.
func (site *TestSite) Prepare() error {
	testDir := CreateTmpDir(site.Name)
	site.Dir = testDir

	err := os.Setenv("DDEV_NONINTERACTIVE", "true")
	util.CheckErr(err)

	cachedSrcDir, _, err := GetCachedArchive(site.Name, site.Name+"_siteArchive", site.ArchiveInternalExtractionPath, site.SourceURL)

	if err != nil {
		site.Cleanup()
		return fmt.Errorf("failed to GetCachedArchive, err=%v", err)
	}
	// We must copy into a directory that does not yet exist :(
	err = os.Remove(site.Dir)
	util.CheckErr(err)

	output.UserOut.Printf("Copying directory %s to %s\n", cachedSrcDir, site.Dir)
	if !nodeps.IsWindows() {
		// Simple cp -r is far, far faster than our fileutil.CopyDir
		cmd := exec.Command("bash", "-c", fmt.Sprintf(`cp -rp %s %s`, cachedSrcDir, site.Dir))
		err = cmd.Run()
	} else {
		err = fileutil.CopyDir(cachedSrcDir, site.Dir)
	}
	if err != nil {
		site.Cleanup()
		return fmt.Errorf("failed to CopyDir from %s to %s, err=%v", cachedSrcDir, site.Dir, err)
	}
	output.UserOut.Println("Copying complete")

	// Remove existing in project registry
	_ = globalconfig.RemoveProjectInfo(site.Name)

	// Create an app. Err is ignored as we may not have
	// a config file to read in from a test site.
	app, err := ddevapp.NewApp(site.Dir, true)
	if err != nil {
		return err
	}
	// Set app name to the name we define for test sites. We'll
	// ignore app name defined in config file if present.
	app.Name = site.Name
	app.Docroot = site.Docroot
	app.UploadDirs = site.UploadDirs
	app.Type = site.Type
	app.WebserverType = site.WebserverType
	detectedType := app.DetectAppType()
	if app.Type != detectedType && app.Type != nodeps.AppTypeGeneric {
		return fmt.Errorf("detected apptype (%s) does not match provided site.Type (%s)", detectedType, site.Type)
	}

	app.WebEnvironment = site.WebEnvironment
	if site.PretestCmd != "" {
		err = os.MkdirAll(app.GetConfigPath("web-entrypoint.d"), 0755)
		if err != nil {
			return err
		}
		err = os.WriteFile(app.GetConfigPath("web-entrypoint.d/pretest.sh"), []byte(site.PretestCmd), 0755)
		if err != nil {
			return fmt.Errorf("failed to write pretest.sh, err=%v", err)
		}
	}
	err = app.ConfigFileOverrideAction(false)
	util.CheckErr(err)

	err = os.MkdirAll(filepath.Join(app.AppRoot, app.Docroot, app.GetUploadDir()), 0777)
	if err != nil {
		return fmt.Errorf("failed to create upload dir for test site: %v", err)
	}

	// Force creation of new global config if none exists.
	_ = globalconfig.ReadGlobalConfig()
	_ = globalconfig.ReadProjectList()

	err = app.WriteConfig()
	if err != nil {
		return fmt.Errorf("failed to write site config for site %s, dir %s, err: %v", app.Name, app.GetAppRoot(), err)
	}

	return nil
}

// Chdir will change to the directory for the site specified by TestSite.
func (site *TestSite) Chdir() func() {
	return Chdir(site.Dir)
}

// Cleanup removes the archive and codebase extraction for a site after a test run has completed.
func (site *TestSite) Cleanup() {
	// CleanupDir checks its own errors.
	CleanupDir(site.Dir)

	_ = globalconfig.RemoveProjectInfo(site.Name)
	siteData := filepath.Join(globalconfig.GetGlobalDdevDir(), site.Name)
	if fileutil.FileExists(siteData) {
		CleanupDir(siteData)
	}
}

// CleanupDir removes a directory specified by string.
func CleanupDir(dir string) {
	err := os.RemoveAll(dir)
	if err != nil {
		output.UserErr.Warn(fmt.Sprintf("Failed to remove directory %s, err: %v", dir, err))
	}
}

// OsTempDir gets os.TempDir() (usually provided by $TMPDIR) but expands any symlinks found within it.
// This wrapper function can prevent problems with docker-for-mac trying to use /var/..., which is not typically
// shared/mounted. It will be expanded via the /var symlink to /private/var/...
func OsTempDir() (string, error) {
	dirName := os.TempDir()
	tmpDir, err := filepath.EvalSymlinks(dirName)
	if err != nil {
		return "", err
	}
	tmpDir = filepath.Clean(tmpDir)
	return tmpDir, nil
}

// SetTestHome sets HOME (and USERPROFILE on Windows) to the given directory.
// On Windows, os.UserHomeDir() reads USERPROFILE, not HOME, so both must be
// set for tests that need to isolate the home directory.
func SetTestHome(t *testing.T, home string) {
	t.Helper()
	t.Setenv("HOME", home)
	if nodeps.IsWindows() {
		t.Setenv("USERPROFILE", home)
	}
}

// CreateTmpDir creates a temporary directory in the homedir
// and returns its path as a string. It's important that it's in
// homedir since Colima doesn't mount things outside that.
func CreateTmpDir(prefix string) string {
	baseTmpDir := filepath.Join(util.GetHomeDir(), "tmp", "ddevtest")
	_ = os.MkdirAll(baseTmpDir, 0755)
	fullPath, err := os.MkdirTemp(baseTmpDir, prefix)
	if err != nil {
		output.UserErr.Fatalf("Failed to create temp directory %s, err=%v", fullPath, err)
	}
	// Make the tmpdir fully writeable/readable
	_ = util.Chmod(fullPath, 0777)
	return fullPath
}

// CopyGlobalDdevDir creates a temporary global config directory for DDEV
// using a temporary directory which is set to $DDEV_XDG_CONFIG_HOME/ddev
// Don't forget to run ResetGlobalDdevDir(t, tmpXdgConfigHomeDir)
// in the test's cleanup function.
func CopyGlobalDdevDir(t *testing.T) string {
	// Create $DDEV_XDG_CONFIG_HOME
	tmpXdgConfigHomeDir := CreateTmpDir("Home_" + util.RandString(5))
	// Global DDEV config directory should be named "ddev"
	tmpGlobalDdevDir := filepath.Join(tmpXdgConfigHomeDir, "ddev")
	// Make sure that the tmpDir/ddev doesn't exist.
	_, err := os.Stat(tmpGlobalDdevDir)
	require.Error(t, err)
	require.True(t, os.IsNotExist(err))
	// Original ~/.ddev dir location
	originalGlobalDdevDir := globalconfig.GetGlobalDdevDirLocation()
	// Make sure that the global config directory is set to ~/.ddev
	require.Equal(t, originalGlobalDdevDir, globalconfig.GetGlobalDdevDir())
	// Make sure that the original global config directory exists
	require.DirExists(t, originalGlobalDdevDir)
	originalGlobalConfig := globalconfig.DdevGlobalConfig
	// Set $DDEV_XDG_CONFIG_HOME for tests (works on all platforms)
	t.Setenv("DDEV_XDG_CONFIG_HOME", tmpXdgConfigHomeDir)
	// Make sure that the global config directory is set to $DDEV_XDG_CONFIG_HOME/ddev
	require.Equal(t, tmpGlobalDdevDir, globalconfig.GetGlobalDdevDir())
	// And it should be created by now
	require.DirExists(t, tmpGlobalDdevDir)
	// Create the global config in $DDEV_XDG_CONFIG_HOME/ddev
	globalconfig.EnsureGlobalConfig()
	// Copy some settings from ~/.ddev to $DDEV_XDG_CONFIG_HOME/ddev
	globalconfig.DdevGlobalConfig.PerformanceMode = originalGlobalConfig.PerformanceMode
	globalconfig.DdevGlobalConfig.NoBindMounts = originalGlobalConfig.NoBindMounts
	globalconfig.DdevGlobalConfig.LastStartedVersion = originalGlobalConfig.LastStartedVersion
	globalconfig.DdevGlobalConfig.RouterHTTPPort = originalGlobalConfig.RouterHTTPPort
	globalconfig.DdevGlobalConfig.RouterHTTPSPort = originalGlobalConfig.RouterHTTPSPort
	globalconfig.DdevGlobalConfig.RouterMailpitHTTPPort = originalGlobalConfig.RouterMailpitHTTPPort
	globalconfig.DdevGlobalConfig.RouterMailpitHTTPSPort = originalGlobalConfig.RouterMailpitHTTPSPort
	globalconfig.DdevGlobalConfig.RouterXHGuiHTTPPort = originalGlobalConfig.RouterXHGuiHTTPPort
	globalconfig.DdevGlobalConfig.RouterXHGuiHTTPSPort = originalGlobalConfig.RouterXHGuiHTTPSPort
	globalconfig.DdevGlobalConfig.TraefikMonitorPort = originalGlobalConfig.TraefikMonitorPort
	err = globalconfig.WriteGlobalConfig(globalconfig.DdevGlobalConfig)
	require.NoError(t, err)
	// Make sure we have the .ddev/bin dir we need for docker-compose and Mutagen
	sourceBinDir := filepath.Join(originalGlobalDdevDir, "bin")
	_, err = os.Stat(sourceBinDir)
	if !os.IsNotExist(err) {
		// Copy ~/.ddev/bin to $DDEV_XDG_CONFIG_HOME/ddev/bin
		err = copy2.Copy(sourceBinDir, filepath.Join(tmpGlobalDdevDir, "bin"))
		require.NoError(t, err)
	}
	// globalconfig.GetMutagenDataDirectory sets MUTAGEN_DATA_DIRECTORY
	_ = globalconfig.GetMutagenDataDirectory()
	require.NotEqual(t, globalconfig.GetHomeMutagenDataDirectory(), globalconfig.GetMutagenDataDirectory())
	// Start mutagen daemon if it's enabled
	if globalconfig.DdevGlobalConfig.IsMutagenEnabled() {
		ddevapp.StartMutagenDaemon()
		t.Logf("started mutagen daemon '%s' with MUTAGEN_DATA_DIRECTORY='%s'", globalconfig.GetMutagenPath(), globalconfig.GetMutagenDataDirectory())
		// Make sure that $MUTAGEN_DATA_DIRECTORY is set to the correct directory
		require.Equal(t, os.Getenv("MUTAGEN_DATA_DIRECTORY"), globalconfig.GetMutagenDataDirectory())
	}

	return tmpXdgConfigHomeDir
}

// ResetGlobalDdevDir removes temporary $DDEV_XDG_CONFIG_HOME directory
func ResetGlobalDdevDir(t *testing.T, tmpXdgConfigHomeDir string) {
	// CLI tests can update the project list in a subprocess.
	require.NoError(t, globalconfig.ReadProjectList())
	var mutagenProjects []*ddevapp.DdevApp
	for _, app := range ddevapp.GetActiveProjects() {
		if info := globalconfig.GetProject(app.Name); info != nil && info.AppRoot == app.AppRoot && app.IsMutagenEnabled() && ddevapp.MutagenSyncExists(app) {
			mutagenProjects = append(mutagenProjects, app)
		}
	}
	// Stop the temporary global directory's own Mutagen daemon
	ddevapp.StopMutagenDaemon("")
	t.Logf("stopped mutagen daemon '%s' with MUTAGEN_DATA_DIRECTORY=%s", globalconfig.GetMutagenPath(), globalconfig.GetMutagenDataDirectory())
	// Keep the temporary data available until the sessions can be handed off.
	tmpMutagenDataDir := globalconfig.GetMutagenDataDirectory()
	if tmpMutagenDataDir != globalconfig.GetHomeMutagenDataDirectory() {
		defer os.RemoveAll(tmpMutagenDataDir)
	}
	defer os.RemoveAll(tmpXdgConfigHomeDir)
	t.Setenv("DDEV_XDG_CONFIG_HOME", "")
	// Make sure that the global config directory is set to ~/.ddev
	originalGlobalDdevDir := globalconfig.GetGlobalDdevDirLocation()
	require.Equal(t, originalGlobalDdevDir, globalconfig.GetGlobalDdevDir())
	// Make sure that the original global config directory exists
	require.DirExists(t, originalGlobalDdevDir)
	// refresh the global config from ~/.ddev
	globalconfig.EnsureGlobalConfig()
	// Set $MUTAGEN_DATA_DIRECTORY
	_ = globalconfig.GetMutagenDataDirectory()

	// Start mutagen daemon if it's enabled
	if globalconfig.DdevGlobalConfig.IsMutagenEnabled() {
		ddevapp.StartMutagenDaemon()
		t.Logf("started mutagen daemon '%s' with MUTAGEN_DATA_DIRECTORY=%s", globalconfig.GetMutagenPath(), globalconfig.GetMutagenDataDirectory())
		// Make sure that $MUTAGEN_DATA_DIRECTORY is set to the correct directory
		require.Equal(t, os.Getenv("MUTAGEN_DATA_DIRECTORY"), globalconfig.GetMutagenDataDirectory())
	}

	// Sync those that ~/.ddev knows again, so later tests find them as before
	for _, previous := range mutagenProjects {
		info := globalconfig.GetProject(previous.Name)
		if info == nil || info.AppRoot != previous.AppRoot {
			continue
		}
		app, err := ddevapp.NewApp(info.AppRoot, true)
		require.NoError(t, err)
		if app.IsMutagenEnabled() {
			t.Logf("restarting %s to sync it with MUTAGEN_DATA_DIRECTORY=%s", app.Name, globalconfig.GetMutagenDataDirectory())
			require.NoError(t, app.Start())
		}
	}
}

// Chdir will change to the directory for the site specified by TestSite.
// It returns an anonymous function which will return to the original working directory when called.
func Chdir(dirPath string) func() {
	curDir, _ := os.Getwd()
	err := os.Chdir(dirPath)
	if err != nil {
		output.UserErr.Errorf("Could not change to directory %s: %v\n", dirPath, err)
	}

	return func() {
		err := os.Chdir(curDir)
		if err != nil {
			output.UserErr.Errorf("Failed to change directory to original dir=%s, err=%v", curDir, err)
		}
	}
}

// ClearDockerEnv unsets env vars set in platform DockerEnv() so that
// they can be set by another test run.
func ClearDockerEnv() {
	envVars := []string{
		"COMPOSE_PROJECT_NAME",
		"DDEV_SITENAME",
		"DDEV_DBIMAGE",
		"DDEV_WEBIMAGE",
		"DDEV_APPROOT",
		"DDEV_HOST_WEBSERVER_PORT",
		"DDEV_HOST_HTTPS_PORT",
		"DDEV_DOCROOT",
		"DDEV_HOSTNAME",
		"DDEV_DB_CONTAINER_COMMAND",
		"DDEV_PHP_VERSION",
		"DDEV_WEBSERVER_TYPE",
		"DDEV_PROJECT_TYPE",
		"DDEV_ROUTER_HTTP_PORT",
		"DDEV_ROUTER_HTTPS_PORT",
		"DDEV_HOST_DB_PORT",
		"DDEV_HOST_WEBSERVER_PORT",
		"DDEV_MAILPIT_PORT",
		"DDEV_MAILPIT_HTTPS_PORT",
		"COLUMNS",
		"LINES",
		"DDEV_XDEBUG_ENABLED",
		"IS_DDEV_PROJECT",
		"DDEV_BUILD_GITHUB_TOKEN",
	}
	for _, env := range envVars {
		err := os.Unsetenv(env)
		if err != nil {
			output.UserErr.Warnf("failed to unset %s: %v\n", env, err)
		}
	}
}

// ContainerCheck determines if a given container name exists and matches a given state
func ContainerCheck(checkName string, checkState string) (bool, error) {
	// Ensure we have DDEV network
	dockerutil.EnsureDdevNetwork()

	c, err := dockerutil.FindContainerByName(checkName)
	if err != nil {
		output.UserErr.Fatal(err)
	}
	if c == nil {
		return false, fmt.Errorf("unable to find container %s", checkName)
	}

	if string(c.State) == checkState {
		return true, nil
	}
	return false, fmt.Errorf("container %s returned %s", checkName, c.State)
}

// GetCachedArchive returns a directory populated with the contents of the specified archive, either from cache or
// from downloading and creating cache.
// siteName is the site.Name used for storage
// prefixString is the prefix used to disambiguate downloads and extracts
// internalExtractionPath is the place in the archive to start extracting
// sourceURL is the actual URL to download.
// Returns the extracted path, the tarball path (both possibly cached), and an error value.
func GetCachedArchive(_, _, internalExtractionPath, sourceURL string) (string, string, error) {
	uniqueName := fmt.Sprintf("%.4x_%s", sha256.Sum256([]byte(sourceURL)), path.Base(sourceURL)) //nolint:forbidigo // URL
	testCache := filepath.Join(globalconfig.GetGlobalDdevDir(), "testcache")
	archiveFullPath := filepath.Join(testCache, "tarballs", uniqueName)
	_ = os.MkdirAll(filepath.Dir(archiveFullPath), 0777)
	extractPath := filepath.Join(testCache, uniqueName)

	// Check to see if we have it cached, if so return it.
	dStat, dErr := os.Stat(extractPath)
	aStat, aErr := os.Stat(archiveFullPath)
	if dErr == nil && dStat.IsDir() && aErr == nil && !aStat.IsDir() {
		return extractPath, archiveFullPath, nil
	}

	// Download if archive does not already exist.
	if aErr != nil {
		output.UserOut.Printf("Downloading %s", sourceURL)

		err := util.DownloadFile(archiveFullPath, sourceURL, false, "")
		if err != nil {
			_ = os.RemoveAll(archiveFullPath)
			return extractPath, archiveFullPath, fmt.Errorf("failed to download url=%s into %s, err=%v", sourceURL, archiveFullPath, err)
		}

		output.UserOut.Printf("Downloaded %s into %s", sourceURL, archiveFullPath)
	}

	err := os.RemoveAll(extractPath)
	if err != nil {
		return extractPath, "", fmt.Errorf("failed to remove %s: %v", extractPath, err)
	}

	if filepath.Ext(archiveFullPath) == ".zip" {
		err = archive.Unzip(archiveFullPath, extractPath, internalExtractionPath)
	} else {
		err = archive.Untar(archiveFullPath, extractPath, internalExtractionPath)
	}

	if err != nil {
		_ = fileutil.PurgeDirectory(extractPath)
		_ = os.RemoveAll(extractPath)
		_ = os.RemoveAll(archiveFullPath)
		return extractPath, archiveFullPath, fmt.Errorf("archive extraction of %s failed err=%v", archiveFullPath, err)
	}

	output.UserOut.Printf("Extracted %s into %s", archiveFullPath, extractPath)

	return extractPath, archiveFullPath, nil
}

// CheckGoroutineOutput makes sure that goroutines
// aren't beyond specified level
func CheckGoroutineOutput(t *testing.T, out string) {
	goroutineLimit := nodeps.GoroutineLimit
	// regex to find "goroutines=4 at exit of main()"
	re := regexp.MustCompile(`goroutines=(\d+) at exit of main\(\)`)
	matches := re.FindAllStringSubmatch(out, -1)
	require.Equal(t, 1, len(matches), "must be exactly one match for goroutines=<value>, DDEV_GOROUTINES=%s actual output='%s'", os.Getenv("DDEV_GOROUTINES"), out)
	num, err := strconv.Atoi(matches[0][1])
	require.NoError(t, err, "can't convert %s to number: %v", matches[0][1])
	require.LessOrEqual(t, num, goroutineLimit, "number of goroutines=%v, higher than limit=%d", num, goroutineLimit)
}

// SkipUnlessDefaultEnvironment skips t unless the test is running with the
// plain default settings: nginx webserver, Mutagen off, bind mounts on,
// normal (non-rootless) Docker. Use it for tests that don't actually check
// webserver type, Mutagen, or rootless Docker - running them again under each
// of those special setups just repeats the same check with nothing new to
// show for it. Mutagen is checked both ways because DDEV_TEST_USE_MUTAGEN sets
// only each project's performance_mode, while the global config carries the
// macOS/Windows default. See ddev/ddev#8696 and ddev/ddev#8919.
func SkipUnlessDefaultEnvironment(t *testing.T) {
	if nodeps.WebserverDefault != nodeps.WebserverNginxFPM ||
		nodeps.PerformanceModeDefault == types.PerformanceModeMutagen ||
		globalconfig.DdevGlobalConfig.IsMutagenEnabled() ||
		nodeps.NoBindMountsDefault ||
		dockerutil.IsPodman() || dockerutil.IsDockerRootless() {
		t.Skip("skipping: this test doesn't depend on webserver type, Mutagen, or rootless Docker, so it only needs to run once, under the plain default setup; see ddev/ddev#8696")
	}
}

// SkipIfNoBindMountsTest skips t in the no-bind-mounts CI job, where Docker
// can't see the host, for a feature that still needs a bind mount.
func SkipIfNoBindMountsTest(t *testing.T, why string) {
	t.Helper()
	if nodeps.IsEnvTrue("DDEV_TEST_NO_BIND_MOUNTS") {
		t.Skipf("Skip because DDEV_TEST_NO_BIND_MOUNTS is set and %s", why)
	}
}

// SkipIfGotestShort skips t when GOTEST_SHORT is set, unless
// DDEV_RUN_TEST_ANYWAY=true. The all-project-types CI job runs every test that
// calls it, IsGotestShort, or UsesAllTestSites with GOTEST_SHORT unset, so
// tests must not read GOTEST_SHORT themselves.
func SkipIfGotestShort(t *testing.T) {
	t.Helper()
	if os.Getenv("GOTEST_SHORT") != "" && nodeps.IsEnvFalse("DDEV_RUN_TEST_ANYWAY") {
		t.Skip("Skip because GOTEST_SHORT is set; set DDEV_RUN_TEST_ANYWAY=true to run it anyway")
	}
}

// IsGotestShort reports whether GOTEST_SHORT is set, for a test that covers
// less when it is.
func IsGotestShort(t *testing.T) bool {
	t.Helper()
	return os.Getenv("GOTEST_SHORT") != ""
}

// UsesAllTestSites marks t as covering every test site, which GOTEST_SHORT
// cuts down to one.
func UsesAllTestSites(t *testing.T) {
	t.Helper()
}

// PortPair is for tests to use naming portsets for tests
type PortPair struct {
	HTTPPort  string
	HTTPSPort string
}
