package cmd

import (
	"fmt"
	"os"
	"testing"

	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/testcommon"
	asrt "github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestUtilityTestCleanupCmd ensures the utility testcleanup only removes diagnostic projects prefixed with 'tryddevproject-'
func TestUtilityTestCleanupCmd(t *testing.T) {
	assert := asrt.New(t)

	origDir, _ := os.Getwd()

	diagnosticAppName := "tryddevproject-" + t.Name()
	otherAppName := TestSites[0].Name
	ensureTestSiteListed(t, TestSites[0])

	testDir := testcommon.CreateTmpDir(diagnosticAppName)
	err := os.Chdir(testDir)
	require.NoError(t, err)

	t.Cleanup(func() {
		err = os.Chdir(origDir)
		assert.NoError(err)
		_ = os.RemoveAll(testDir)
	})

	out, err := exec.RunHostCommand(DdevBin, "config", "--project-name", diagnosticAppName)
	require.NoError(t, err, "Failed to run ddev config: %s", out)

	out, err = exec.RunHostCommand(DdevBin, "utility", "testcleanup")
	require.NoError(t, err, "Failed to run ddev utility testcleanup: %s", out)

	assert.NotContains(out, fmt.Sprintf("Project %s was deleted", otherAppName))
	assert.Contains(out, fmt.Sprintf("Project %s was deleted", diagnosticAppName))
	assert.Contains(out, "Finished cleaning ddev diagnostic projects")

	out, err = exec.RunCommand(DdevBin, []string{"describe", diagnosticAppName})
	assert.Error(err, "Expected an error when describing a deleted project")
	assert.Contains(out, "could not find requested project")
}
