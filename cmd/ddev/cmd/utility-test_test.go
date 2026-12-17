package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/testcommon"
	"github.com/stretchr/testify/require"
)

// TestCmdUtilityTest ensures that `ddev utility test` has basic functionality
func TestCmdUtilityTest(t *testing.T) {
	testcommon.SkipUnlessDefaultEnvironment(t)
	origDir, _ := os.Getwd()
	site := TestSites[0]
	_ = os.Chdir(site.Dir)
	t.Cleanup(func() {
		_ = os.Chdir(origDir)
	})

	t.Setenv("DDEV_NONINTERACTIVE", "true")
	t.Setenv("DDEV_DEBUG", "true")

	reportFile := filepath.Join(globalconfig.GetGlobalDdevDir(), "ddev-utility-test.txt")
	// A previous report with a looser mode must be replaced and made private.
	err := os.WriteFile(reportFile, []byte("old report"), 0644)
	require.NoError(t, err)
	err = os.Chmod(reportFile, 0644)
	require.NoError(t, err)
	testProjectGlob := filepath.Join(filepath.Dir(site.Dir), "tryddevproject-*")
	testProjectsBefore, err := filepath.Glob(testProjectGlob)
	require.NoError(t, err)

	out, err := exec.RunHostCommand(DdevBin, "utility", "test")
	require.NoError(t, err, "out=%s", out)
	require.Contains(t, out, "OS Information")
	require.Contains(t, out, "webserver_type:")
	if nodeps.IsLinux() {
		require.Contains(t, out, "Distro:")
	}
	if !nodeps.IsWindows() {
		require.Contains(t, out, "PING dkdkd.ddev.site")
	}

	// The report is written to the global DDEV directory and readable only by the user.
	require.Contains(t, out, filepath.ToSlash(reportFile))
	info, err := os.Stat(reportFile)
	require.NoError(t, err)
	require.NotZero(t, info.Size())
	if !nodeps.IsWindows() {
		require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	}
	report, err := os.ReadFile(reportFile)
	require.NoError(t, err)
	require.Contains(t, string(report), "OS Information")
	require.NotContains(t, string(report), "old report")

	// The test project directory is removed when the test finishes.
	testProjectsAfter, err := filepath.Glob(testProjectGlob)
	require.NoError(t, err)
	require.ElementsMatch(t, testProjectsBefore, testProjectsAfter, "ddev utility test left a tryddevproject-* directory behind")
	require.NotContains(t, out, "Unable to remove the test project files")
}
