package cmd

import (
	"os"
	"testing"

	"github.com/ddev/ddev/pkg/exec"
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
}
