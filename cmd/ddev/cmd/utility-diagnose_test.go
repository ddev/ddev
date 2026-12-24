package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/testcommon"
	"github.com/ddev/ddev/pkg/util"
	"github.com/stretchr/testify/require"
)

// TestUtilityDiagnoseCmd tests basic functionality of ddev utility diagnose
func TestUtilityDiagnoseCmd(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	// Test in non-project directory
	t.Run("NonProjectDirectory", func(t *testing.T) {
		origDir, _ := os.Getwd()
		tmpDir := testcommon.CreateTmpDir("TestUtilityDiagnose-NonProject")
		t.Cleanup(func() {
			_ = os.RemoveAll(tmpDir)
			_ = os.Chdir(origDir)
		})

		err := os.Chdir(tmpDir)
		require.NoError(t, err)

		// Should run but warn about not being in a project
		out, _ := exec.RunHostCommand(DdevBin, "utility", "diagnose")
		// May fail due to not being in project, but should produce output
		require.Contains(t, out, "DDEV Diagnostic Report")
		require.Contains(t, out, "Environment")
		require.Contains(t, out, "Docker Environment")
	})

	// Test with basic project
	t.Run("BasicProject", func(t *testing.T) {
		projectDir := copyDiagnoseTestProject(t, testcommon.CreateTmpDir("TestUtilityDiagnose-BasicProject"), "BasicProject")
		t.Cleanup(testcommon.Chdir(projectDir))

		out, err := exec.RunHostCommand(DdevBin, "utility", "diagnose")
		require.NoError(t, err, "ddev utility diagnose failed\n==== ddev utility diagnose output ====\n%s\n==== end ddev utility diagnose output ====", out)
		require.Contains(t, out, "DDEV Diagnostic Report")
		require.Contains(t, out, "Current Project")
		require.Contains(t, out, "Name: test-diagnose-basic")
		require.Contains(t, out, "Type: php")
	})

	// Test with customizations
	t.Run("ProjectWithCustomizations", func(t *testing.T) {
		projectDir := copyDiagnoseTestProject(t, testcommon.CreateTmpDir("TestUtilityDiagnose-ProjectWithCustomizations"), "ProjectWithCustomizations")
		t.Cleanup(testcommon.Chdir(projectDir))

		out, err := exec.RunHostCommand(DdevBin, "utility", "diagnose")
		require.NoError(t, err, "ddev utility diagnose failed\n==== ddev utility diagnose output ====\n%s\n==== end ddev utility diagnose output ====", out)
		require.Contains(t, out, "Custom configuration detected")
		require.Contains(t, out, ".ddev/.env")
	})

	// Test outside home directory warning
	t.Run("OutsideHomeDirectory", func(t *testing.T) {
		// Only test on systems where we can easily test outside home
		if nodeps.IsEnvFalse("DDEV_TEST_OUTSIDE_HOME") {
			t.Skip("Skipping outside home test - set DDEV_TEST_OUTSIDE_HOME=true to enable")
		}

		// testcommon.CreateTmpDir is under ~/tmp, so use the system temp dir instead.
		tmpDir, err := os.MkdirTemp("", "TestUtilityDiagnose-OutsideHome")
		require.NoError(t, err)
		projectDir := copyDiagnoseTestProject(t, tmpDir, "BasicProject")
		homeDir := util.GetHomeDir()
		if homeDir != "" && strings.HasPrefix(tmpDir, homeDir) {
			t.Skipf("Skipping outside home test, temp dir %s is inside home directory %s", tmpDir, homeDir)
		}
		t.Cleanup(testcommon.Chdir(projectDir))

		out, _ := exec.RunHostCommand(DdevBin, "utility", "diagnose")
		require.Contains(t, out, "should usually be in a subdirectory of your home directory")
	})
}

// copyDiagnoseTestProject copies testdata/TestUtilityDiagnoseCmd/<name> into
// tmpDir, because ddev writes generated files into the project it runs in.
// It removes tmpDir when the test ends.
func copyDiagnoseTestProject(t *testing.T, tmpDir string, name string) string {
	t.Helper()
	t.Cleanup(func() { _ = os.RemoveAll(tmpDir) })
	projectDir := filepath.Join(tmpDir, name)
	err := fileutil.CopyDir(filepath.Join("testdata", "TestUtilityDiagnoseCmd", name), projectDir)
	require.NoError(t, err)
	return projectDir
}
