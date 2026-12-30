package cmd

import (
	"os"
	"testing"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
)

// TestCmdStartStopService checks --service, and that web commands don't start a db that was left out.
// See https://github.com/ddev/ddev/issues/9133
func TestCmdStartStopService(t *testing.T) {
	site := TestSites[0]
	origDir, _ := os.Getwd()
	err := os.Chdir(site.Dir)
	require.NoError(t, err)

	app, err := ddevapp.NewApp(site.Dir, false)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = os.Chdir(origDir)
		_ = app.Start()
	})
	err = app.Stop(false, false)
	require.NoError(t, err)

	hasContainer := func(service string) bool {
		c, err := app.FindContainerByType(service)
		require.NoError(t, err)
		return c != nil
	}

	out, err := exec.RunHostCommand(DdevBin, "start", "-y", "-s", "web")
	require.NoError(t, err, "output='%s'", out)
	require.Contains(t, out, "Successfully started web in "+site.Name)
	require.True(t, hasContainer("web"))
	require.False(t, hasContainer("db"))

	for _, args := range [][]string{{"exec", "true"}, {"composer", "--version"}, {"xdebug", "status"}} {
		out, err = exec.RunHostCommand(DdevBin, args...)
		require.NoError(t, err, "args=%v output='%s'", args, out)
		require.False(t, hasContainer("db"), "ddev %v started db", args)
	}

	out, err = exec.RunHostCommand(DdevBin, "exec", "-s", "db", "true")
	require.NoError(t, err, "output='%s'", out)
	require.True(t, hasContainer("db"))

	out, err = exec.RunHostCommand(DdevBin, "stop", "-s", "db")
	require.NoError(t, err, "output='%s'", out)
	require.Contains(t, out, "Stopped db in "+site.Name)
	require.NotContains(t, out, "still in use")
	require.True(t, hasContainer("web"))
	require.False(t, hasContainer("db"))

	out, err = exec.RunHostCommand(DdevBin, "stop", "-s", "db")
	require.NoError(t, err, "output='%s'", out)
	require.Contains(t, out, "Already stopped in "+site.Name+": db")

	for _, args := range [][]string{
		{"start", "-s", "web", "--all"},
		{"start", "-s", "web", "--profiles=busybox"},
		{"stop", "-s", "web", "--all"},
		{"stop", "-s", "web", "--remove-data"},
		{"utility", "rebuild", "-s", "web", "--all"},
	} {
		out, err = exec.RunHostCommand(DdevBin, args...)
		require.Error(t, err, "args=%v", args)
		require.Contains(t, out, "were all set", "args=%v", args)
	}
	for _, args := range [][]string{{"start"}, {"stop"}, {"restart"}, {"utility", "rebuild"}} {
		for _, value := range []string{"", "web,"} {
			out, err = exec.RunHostCommand(DdevBin, append(args, "-s", value)...)
			require.Error(t, err, "args=%v value='%s'", args, value)
			require.Contains(t, out, "--service needs a service name", "args=%v value='%s'", args, value)
		}
	}
	require.True(t, hasContainer("web"))

	out, err = exec.RunHostCommand(DdevBin, "start", "-y", "-s", "db")
	require.NoError(t, err, "output='%s'", out)

	// The containers exit in a reboot, and rebuilding web must bring db back too.
	ctx, apiClient, err := dockerutil.GetDockerClient()
	require.NoError(t, err)
	timeout := 30
	for _, service := range []string{"web", "db"} {
		c, err := app.FindContainerByType(service)
		require.NoError(t, err)
		_, err = apiClient.ContainerStop(ctx, c.ID, client.ContainerStopOptions{Timeout: &timeout})
		require.NoError(t, err)
	}
	out, err = exec.RunHostCommand(DdevBin, "utility", "rebuild", "--cache")
	require.NoError(t, err, "output='%s'", out)
	require.True(t, app.ServiceReady("web"))
	require.True(t, app.ServiceReady("db"))
}
