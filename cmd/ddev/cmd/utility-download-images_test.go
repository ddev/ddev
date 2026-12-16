package cmd

import (
	"os"
	"testing"

	"github.com/ddev/ddev/pkg/docker"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/testcommon"
	asrt "github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestUtilityDownloadImages tests ddev utility download-images
func TestUtilityDownloadImages(t *testing.T) {
	assert := asrt.New(t)

	// Create a temporary directory and switch to it.
	origDir, _ := os.Getwd()

	testDir := testcommon.CreateTmpDir(t.Name())
	err := os.Chdir(testDir)
	require.NoError(t, err)

	t.Cleanup(func() {
		_, err = exec.RunHostCommand(DdevBin, "delete", "-Oy", t.Name())
		assert.NoError(err)

		err = os.Chdir(origDir)
		assert.NoError(err)
		_ = os.RemoveAll(testDir)
	})

	out, err := exec.RunHostCommand(DdevBin, "config", "--project-name", t.Name())
	require.NoError(t, err, "Failed to run ddev config: %s", out)

	t.Setenv("DDEV_DEBUG", "true")
	out, err = exec.RunHostCommand(DdevBin, "utility", "download-images")
	require.NoError(t, err, "Failed to run ddev utility download-images: %s", out)
	assert.Contains(out, docker.GetWebImage())
	assert.Contains(out, docker.GetRouterImage())
	assert.Contains(out, "Successfully downloaded DDEV images")
}
