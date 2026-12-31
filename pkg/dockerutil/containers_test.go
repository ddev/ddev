package dockerutil_test

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/ddev/ddev/pkg/ddevapp"
	ddevImages "github.com/ddev/ddev/pkg/docker"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/output"
	"github.com/ddev/ddev/pkg/testcommon"
	"github.com/ddev/ddev/pkg/util"
	"github.com/ddev/ddev/pkg/versionconstants"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	asrt "github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var testContainerName = "TestDockerUtils"

func init() {
	globalconfig.EnsureGlobalConfig()
	dockerutil.EnsureDdevNetwork()
}

func TestMain(m *testing.M) { os.Exit(testMain(m)) }

func testMain(m *testing.M) int {
	testcommon.ClearDockerEnv()

	_ = os.Setenv("DDEV_NONINTERACTIVE", "true")
	_ = os.Setenv("MUTAGEN_DATA_DIRECTORY", globalconfig.GetMutagenDataDirectory())

	labels := map[string]string{
		"com.ddev.site-name":        testContainerName,
		"com.docker.compose.oneoff": "False",
	}

	// Prep Docker container for Docker util tests. The tag can be local for
	// another platform only, as TestPlatformOverride leaves it on OrbStack.
	// Socktainer reports the host OS, darwin, but runs linux images.
	serverVersion, err := dockerutil.GetServerVersion()
	if err != nil {
		output.UserErr.Errorf("Failed to get Docker server version: %v", err)
		return 6
	}
	err = dockerutil.PullImages([]types.ServiceConfig{{
		Image:    ddevImages.GetWebImage(),
		Platform: "linux/" + serverVersion.Arch,
	}}, false)
	if err != nil {
		output.UserErr.Errorf("Failed to pull test image: %v", err)
		return 7
	}

	foundContainer, _ := dockerutil.FindContainerByLabels(labels)

	if foundContainer != nil {
		err = dockerutil.RemoveContainer(foundContainer.ID)
		if err != nil {
			output.UserErr.Errorf("-- FAIL: dockerutils_test TestMain failed to remove container %s: %v", foundContainer.ID, err)
			return 5
		}
	}

	containerID, err := startTestContainer()
	if err != nil {
		output.UserErr.Errorf("-- FAIL: dockerutils_test failed to start test container: %v", err)
		return 3
	}
	defer func() {
		foundContainer, _ := dockerutil.FindContainerByLabels(labels)
		if foundContainer != nil {
			err = dockerutil.RemoveContainer(foundContainer.ID)
			if err != nil {
				output.UserErr.Warningf("-- FAIL: dockerutils_test failed to remove test container '%v': %v", foundContainer, err)
			}
		}
	}()

	output.UserOut.Printf("ContainerWait at %v", time.Now())
	out, err := dockerutil.ContainerWait(60, map[string]string{
		"com.ddev.site-name":        testContainerName,
		"com.docker.compose.oneoff": "False",
	})
	output.UserOut.Printf("ContainerWait returned at %v out='%s' err='%v'", time.Now(), out, err)

	if err != nil {
		logout, _ := exec.RunHostCommand("docker", "logs", containerID)
		inspectOut, _ := exec.RunHostCommand("sh", "-c", fmt.Sprintf("docker inspect %s|jq -r '.[0].State.Health.Log'", containerID))
		output.UserErr.Printf("FAIL: dockerutils_test testMain failed to ContainerWait for container: %v, logs\n========= container logs ======\n%s\n======= end logs =======\n==== health log =====\ninspectOut\n%s\n========", err, logout, inspectOut)
		return 4
	}
	exitStatus := m.Run()

	return exitStatus
}

// Start container for tests; returns containerID, error
func startTestContainer() (string, error) {
	portBinding := map[network.Port][]network.PortBinding{
		network.MustParsePort("80/tcp"): {
			{HostPort: "8889"},
		},
		network.MustParsePort("8025/tcp"): {
			{HostPort: "8890"},
		}}
	containerID, _, err := dockerutil.RunSimpleContainer(ddevImages.GetWebImage(), testContainerName, nil, nil, []string{
		"HOTDOG=superior-to-corndog",
		"POTATO=future-fry",
		"DDEV_WEBSERVER_TYPE=nginx-fpm",
	}, nil, "33", false, true, map[string]string{
		"com.docker.compose.service": "web",
		"com.ddev.site-name":         testContainerName,
		"com.docker.compose.oneoff":  "False",
	}, portBinding, nil)
	if err != nil {
		return "", err
	}

	return containerID, nil
}

// TestGetContainerUser to make sure that the user provisioned in the container has
// the proper uid/gid/username characteristics.
func TestGetContainerUser(t *testing.T) {
	origDir, _ := os.Getwd()

	// Create temporary directory for test project
	testDir := testcommon.CreateTmpDir(t.Name())
	projName := t.Name()

	t.Cleanup(func() {
		_ = os.Chdir(origDir)
		app, err := ddevapp.GetActiveApp(projName)
		if err == nil {
			_ = app.Stop(true, false)
		}
		_ = os.RemoveAll(testDir)
		testcommon.ClearDockerEnv()
	})

	// Clean up any existing name conflicts
	app, err := ddevapp.GetActiveApp(projName)
	if err == nil {
		err = app.Stop(true, false)
		require.NoError(t, err)
	}

	// Create new app
	app, err = ddevapp.NewApp(testDir, false)
	require.NoError(t, err)
	app.Type = nodeps.AppTypePHP
	app.Name = projName
	err = app.WriteConfig()
	require.NoError(t, err)

	defer util.TimeTrackC(fmt.Sprintf("%s %s", projName, t.Name()))()

	err = app.Restart()
	require.NoError(t, err)

	uid, gid, username := dockerutil.GetContainerUser()

	for _, service := range []string{"web", "db"} {
		expectedUID, expectedGID, expectedUsername := uid, gid, username
		// Rootless Docker maps the host user to UID 0 inside the container's user namespace,
		// so the web service is explicitly set to 0:0 when bind mounts are active (see compose_yaml.go).
		if service == "web" && dockerutil.IsDockerRootless() && !globalconfig.DdevGlobalConfig.NoBindMounts {
			expectedUID, expectedGID, expectedUsername = "0", "0", "root"
		}

		out, _, err := app.Exec(&ddevapp.ExecOpts{
			Service: service,
			Cmd:     "id -un",
		})
		require.NoError(t, err)
		require.Equal(t, expectedUsername, strings.Trim(out, "\r\n"))

		out, _, err = app.Exec(&ddevapp.ExecOpts{
			Service: service,
			Cmd:     "id -u",
		})
		require.NoError(t, err)
		require.Equal(t, expectedUID, strings.Trim(out, "\r\n"))

		out, _, err = app.Exec(&ddevapp.ExecOpts{
			Service: service,
			Cmd:     "id -g",
		})
		require.NoError(t, err)
		require.Equal(t, expectedGID, strings.Trim(out, "\r\n"))
	}
}

// TestGetContainerHealth tests the function for processing container readiness.
func TestGetContainerHealth(t *testing.T) {
	if dockerutil.IsAppleContainer() {
		t.Skip("Skipping until socktainer returns healthcheck output in docker inspect; remove then")
	}
	assert := asrt.New(t)
	ctx, apiClient, err := dockerutil.GetDockerClient()
	if err != nil {
		t.Fatalf("Could not get docker client: %v", err)
	}

	labels := map[string]string{
		"com.ddev.site-name":        testContainerName,
		"com.docker.compose.oneoff": "False",
	}

	t.Cleanup(func() {
		c, err := dockerutil.FindContainerByLabels(labels)
		if err == nil || c != nil {
			err = dockerutil.RemoveContainer(c.ID)
			assert.NoError(err)
		}

		// Make sure test container exists again
		_, err = startTestContainer()
		assert.NoError(err)
		healthDetail, err := dockerutil.ContainerWait(30, labels)
		assert.NoError(err, "healthDetail='%s'", healthDetail)

		c, err = dockerutil.FindContainerByLabels(labels)
		assert.NoError(err)
		assert.NotNil(c)

		status, healthDetail := dockerutil.GetContainerHealth(c)
		assert.Contains(healthDetail, "/var/www/html:OK mailpit:OK phpstatus:OK")
		assert.Equal("healthy", status)
	})

	c, err := dockerutil.FindContainerByLabels(labels)
	require.NoError(t, err)
	require.NotNil(t, c)

	status, log := dockerutil.GetContainerHealth(c)
	assert.Equal("healthy", status, "container should be healthy; log=%v", log)

	// Now stop the container and make sure it's exited
	timeout := 10
	_, err = apiClient.ContainerStop(ctx, c.ID, client.ContainerStopOptions{Timeout: &timeout})
	assert.NoError(err)

	status, log = dockerutil.GetContainerHealth(c)
	assert.Equal("exited", status, "container should be exited; log=%v", log)
	assert.NoError(err)
}

// TestContainerWait tests the error cases for the container check wait loop.
func TestContainerWait(t *testing.T) {
	if dockerutil.IsAppleContainer() {
		t.Skip("Skipping until socktainer returns healthcheck output in docker inspect; remove then")
	}
	assert := asrt.New(t)

	labels := map[string]string{
		"com.ddev.site-name":        testContainerName,
		"com.docker.compose.oneoff": "False",
	}

	// We should have `testContainerName' already running, it was started by
	// startTestContainer(). And we don't delete it.

	// Try a zero-wait, should show timed-out
	_, err := dockerutil.ContainerWait(0, labels)
	require.Error(t, err)
	require.Contains(t, err.Error(), "health check timed out")

	// Try 30-second wait for "healthy", should show OK
	healthDetail, err := dockerutil.ContainerWait(30, labels)
	require.NoError(t, err)

	require.Contains(t, healthDetail, "phpstatus:OK")

	// Try a nonexistent container, should get error
	labels = map[string]string{"com.ddev.site-name": "nothing-there"}
	// Make sure none already exist
	_ = dockerutil.RemoveContainersByLabels(labels)

	_, err = dockerutil.ContainerWait(1, labels)
	require.Error(t, err)
	require.Contains(t, err.Error(), "failed to query container")

	// If we run a quick container, and it immediately exits, ContainerWait should find it is not there
	// and note that it exited.
	labels = map[string]string{"test": "quickexit"}
	// Make sure none already exist
	_ = dockerutil.RemoveContainersByLabels(labels)
	c1, _, err := dockerutil.RunSimpleContainer(versionconstants.UtilitiesImage, t.Name()+"-quickexit-"+util.RandString(5), []string{"ls"}, nil, nil, nil, "0", false, true, labels, nil, nil)
	t.Cleanup(func() {
		_ = dockerutil.RemoveContainer(c1)
		assert.NoError(err, "failed to remove container %v (%s)", labels, c1)
	})
	require.NoError(t, err)
	_, err = dockerutil.ContainerWait(5, labels)
	require.Error(t, err)
	require.Contains(t, err.Error(), "container exited")

	// If we run a container that does not have a healthcheck
	// it should be found as good immediately
	labels = map[string]string{"test": "nohealthcheck"}
	// Make sure none already exist
	_ = dockerutil.RemoveContainersByLabels(labels)

	c2, _, err := dockerutil.RunSimpleContainer(versionconstants.UtilitiesImage, t.Name()+"-nohealthcheck-busybox-sleep-60-"+util.RandString(5), []string{"sleep", "60"}, nil, nil, nil, "0", false, true, labels, nil, nil)
	t.Cleanup(func() {
		err = dockerutil.RemoveContainer(c2)
		assert.NoError(err, "failed to remove container (sleep 60) %v (%s)", labels, c2)
	})
	require.NoError(t, err)
	_, err = dockerutil.ContainerWait(5, labels)
	require.NoError(t, err)

	ddevWebserver := ddevImages.GetWebImage()
	// If we run a container that *does* have a healthcheck but it's unhealthy
	// then ContainerWait shouldn't return until specified wait, and should fail
	// Use ddev-webserver for this; it won't have good health on normal run
	labels = map[string]string{"test": "hashealthcheckbutunhealthy"}
	// Make sure none already exist
	_ = dockerutil.RemoveContainersByLabels(labels)
	c3, _, err := dockerutil.RunSimpleContainer(ddevWebserver, t.Name()+"-hashealthcheckbutunhealthy-"+util.RandString(5), []string{"sleep", "5"}, nil, []string{"DDEV_WEBSERVER_TYPE=nginx-fpm"}, nil, "0", false, true, labels, nil, nil)
	t.Cleanup(func() {
		err = dockerutil.RemoveContainer(c3)
		assert.NoError(err, "failed to remove container %v (%s)", labels, c3)
	})
	require.NoError(t, err)
	_, err = dockerutil.ContainerWait(3, labels)
	require.Error(t, err)
	require.Contains(t, err.Error(), "timed out without becoming healthy")

	// If we run a container that *does* have a healthcheck but it's not healthy for a while
	// then ContainerWait should detect failure early, but should succeed later
	labels = map[string]string{"test": "hashealthcheckbutbad"}
	// Make sure none already exist
	_ = dockerutil.RemoveContainersByLabels(labels)
	c4, _, err := dockerutil.RunSimpleContainer(ddevWebserver, t.Name()+"-hashealthcheckbutbad2-"+util.RandString(5), []string{"bash", "-c", "sleep 5 && /start.sh"}, nil, []string{"DDEV_WEBSERVER_TYPE=nginx-fpm"}, nil, "0", false, true, labels, nil, nil)
	t.Cleanup(func() {
		err = dockerutil.RemoveContainer(c4)
		assert.NoError(err, "failed to remove container %v (%s)", labels, c4)
	})
	require.NoError(t, err)
	_, err = dockerutil.ContainerWait(3, labels)
	require.Error(t, err)
	require.Contains(t, err.Error(), "timed out without becoming healthy")
	// Try it again, wait 60s for health; on macOS it usually takes about 2s for ddev-webserver to become healthy
	out, err := dockerutil.ContainerWait(60, labels)
	require.NoError(t, err, "output=%s", out)
}

// TestVolumesHeldByRunningContainers checks that only a running container
// holds a volume, and only the volumes it mounts.
func TestVolumesHeldByRunningContainers(t *testing.T) {
	held := "test-volume-held-" + util.RandString(6)
	free := "test-volume-free-" + util.RandString(6)
	labels := map[string]string{"test": "volumesheld"}
	_ = dockerutil.RemoveContainersByLabels(labels)
	cID, _, err := dockerutil.RunSimpleContainer(versionconstants.UtilitiesImage, t.Name()+"-"+util.RandString(5), []string{"sleep", "120"}, nil, nil, []string{held + ":/mnt/held"}, "0", false, true, labels, nil, nil)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = dockerutil.RemoveContainer(cID)
		_ = dockerutil.RemoveVolume(held)
		_ = dockerutil.RemoveVolume(free)
	})
	_, err = dockerutil.CreateVolume(free, "local", nil, nil)
	require.NoError(t, err)

	got, err := dockerutil.VolumesHeldByRunningContainers([]string{held, free})
	require.NoError(t, err)
	require.Equal(t, map[string]bool{held: true}, got)

	ctx, apiClient, err := dockerutil.GetDockerClient()
	require.NoError(t, err)
	_, err = apiClient.ContainerStop(ctx, cID, client.ContainerStopOptions{})
	require.NoError(t, err)
	got, err = dockerutil.VolumesHeldByRunningContainers([]string{held, free})
	require.NoError(t, err)
	require.Empty(t, got, "a stopped container holds no volume")
}

func TestContainerWaitShowsLogsInCI(t *testing.T) {
	origDebug := globalconfig.DdevDebug
	globalconfig.DdevDebug = false
	t.Cleanup(func() { globalconfig.DdevDebug = origDebug })

	labels := map[string]string{"test": "failedlogsinci"}
	_ = dockerutil.RemoveContainersByLabels(labels)
	cID, _, err := dockerutil.RunSimpleContainer(versionconstants.UtilitiesImage, t.Name()+"-"+util.RandString(5), []string{"sh", "-c", "echo FAILED_CONTAINER_MARKER; exit 1"}, nil, nil, nil, "0", false, true, labels, nil, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = dockerutil.RemoveContainer(cID) })

	for _, ci := range []string{"true", "false"} {
		t.Setenv("CI", ci)
		capture := util.CaptureUserErr()
		_, err = dockerutil.ContainerWait(5, labels)
		out := capture()
		require.Error(t, err)
		require.Contains(t, err.Error(), "container exited")
		if ci == "true" {
			require.Contains(t, out, "Logs from failed")
			require.Contains(t, out, "FAILED_CONTAINER_MARKER")
		} else {
			require.NotContains(t, out, "FAILED_CONTAINER_MARKER")
		}
	}
}

// TestGetAppContainers looks for container with sitename dockerutils-test
func TestGetAppContainers(t *testing.T) {
	assert := asrt.New(t)
	containers, err := dockerutil.GetAppContainers(testContainerName)
	assert.NoError(err)
	assert.Contains(containers[0].Image, versionconstants.WebImg)
}

// TestCacheContainers checks that cached lookups find what Docker finds
func TestCacheContainers(t *testing.T) {
	lookups := []map[string]string{
		{"com.ddev.site-name": testContainerName, "com.docker.compose.service": "web"},
		{"com.ddev.site-name": testContainerName, "com.docker.compose.oneoff": ""},
		{"com.ddev.site-name": testContainerName, "com.docker.compose.service": "db"},
		{"com.ddev.site-name": testContainerName, "no.such.label": ""},
	}
	names := []string{testContainerName, testContainerName[:len(testContainerName)-1], "no-such-container"}
	find := func() (ids []string) {
		for _, labels := range lookups {
			containers, err := dockerutil.FindContainersByLabels(labels)
			require.NoError(t, err)
			ids = append(ids, fmt.Sprint(len(containers)))
			for _, c := range containers {
				ids = append(ids, c.ID)
			}
		}
		for _, name := range names {
			c, err := dockerutil.FindContainerByName(name)
			require.NoError(t, err)
			if c != nil {
				ids = append(ids, c.ID)
			}
			ids = append(ids, "|")
		}
		return ids
	}

	want := find()
	require.Equal(t, "1", want[0], "the test container should be found")
	release := dockerutil.CacheContainers()
	require.Equal(t, want, find())
	release()
	require.Equal(t, want, find())
}

// TestFindContainerByName does a simple test of FindContainerByName()
func TestFindContainerByName(t *testing.T) {
	assert := asrt.New(t)

	pwd, _ := os.Getwd()
	pwd, _ = filepath.Abs(pwd)
	testdata := filepath.Join(pwd, "testdata")
	assert.DirExists(testdata)
	containerName := t.Name() + fileutil.RandomFilenameBase()

	// Make sure we don't already have one running
	c, err := dockerutil.FindContainerByName(containerName)
	assert.NoError(err)
	if err == nil && c != nil {
		err = dockerutil.RemoveContainer(c.ID)
		assert.NoError(err)
	}

	// Run a container, don't remove it.
	cID, _, err := dockerutil.RunSimpleContainer(versionconstants.UtilitiesImage, containerName, []string{"sleep", "2"}, nil, nil, nil, "25", false, false, nil, nil, nil)
	require.NoError(t, err)

	defer func() {
		_ = dockerutil.RemoveContainer(cID)
	}()

	// Now find the container by name
	c, err = dockerutil.FindContainerByName(containerName)
	assert.NoError(err)
	require.NotNil(t, c)
	// Remove it
	err = dockerutil.RemoveContainer(c.ID)
	assert.NoError(err)

	// Verify that we no longer find it.
	c, err = dockerutil.FindContainerByName(containerName)
	assert.NoError(err)
	assert.Nil(c)
}

func TestGetContainerEnv(t *testing.T) {
	assert := asrt.New(t)

	c, err := dockerutil.FindContainerByLabels(map[string]string{
		"com.ddev.site-name":        testContainerName,
		"com.docker.compose.oneoff": "False",
	})
	assert.NoError(err)
	require.NotEmpty(t, c)

	env := dockerutil.GetContainerEnv("HOTDOG", *c)
	assert.Equal("superior-to-corndog", env)
	env = dockerutil.GetContainerEnv("POTATO", *c)
	assert.Equal("future-fry", env)
	env = dockerutil.GetContainerEnv("NONEXISTENT", *c)
	assert.Equal("", env)
}

// TestRunSimpleContainer does a simple test of RunSimpleContainer()
func TestRunSimpleContainer(t *testing.T) {
	basename := fileutil.RandomFilenameBase()
	pwd, _ := os.Getwd()
	pwd, _ = filepath.Abs(pwd)
	// A volume, not a bind mount, so the test also runs where Docker can't see the host files
	volume := "TestRunSimpleContainer" + basename
	t.Cleanup(func() { _ = dockerutil.RemoveVolume(volume) })
	err := dockerutil.CopyIntoVolume(filepath.Join(pwd, "testdata", "simplescript.sh"), volume, "", "25", "", true)
	require.NoError(t, err)
	tempmount := []string{volume + ":/tempmount"}

	// Try the success case; script found, runs, all good.
	_, out, err := dockerutil.RunSimpleContainer("busybox:latest", "TestRunSimpleContainer"+basename, []string{"//tempmount/simplescript.sh"}, nil, []string{"TEMPENV=someenv"}, tempmount, "25", true, false, nil, nil, nil)
	require.NoError(t, err)
	require.Contains(t, out, "simplescript.sh; TEMPENV=someenv UID=25")
	require.Contains(t, out, "stdout is captured")
	require.Contains(t, out, "stderr is also captured")

	// Try the case of running nonexistent script
	_, _, err = dockerutil.RunSimpleContainer("busybox:latest", "TestRunSimpleContainer"+basename, []string{"nocommandbythatname"}, nil, []string{"TEMPENV=someenv"}, tempmount, "25", true, false, nil, nil, nil)
	require.ErrorContains(t, err, "failed to start container")

	// Try the case of running a script that fails
	_, _, err = dockerutil.RunSimpleContainer("busybox:latest", "TestRunSimpleContainer"+basename, []string{"/tempmount/simplescript.sh"}, nil, []string{"TEMPENV=someenv", "ERROROUT=true"}, tempmount, "25", true, false, nil, nil, nil)
	require.Error(t, err)
	if err != nil {
		require.Contains(t, err.Error(), "container run failed with exit code 5")
	}

	// Provide an unqualified tag name
	_, _, err = dockerutil.RunSimpleContainer("busybox", "TestRunSimpleContainer"+basename, nil, nil, nil, nil, "", true, false, nil, nil, nil)
	require.Error(t, err)
	if err != nil {
		require.Contains(t, err.Error(), "image name must specify tag")
	}

	// Provide a malformed tag name
	_, _, err = dockerutil.RunSimpleContainer("busybox:", "TestRunSimpleContainer"+basename, nil, nil, nil, nil, "", true, false, nil, nil, nil)
	require.Error(t, err)
	if err != nil {
		require.Contains(t, err.Error(), "malformed tag provided")
	}
}

// TestRunSimpleContainerExtended tests the timeout and detach behavior of RunSimpleContainerExtended.
func TestRunSimpleContainerExtended(t *testing.T) {
	basename := util.RandString(6)

	// timeout=0 means detach: should return immediately without waiting for the container to finish.
	err := dockerutil.Pull("busybox:latest")
	require.NoError(t, err)
	containerName := "TestRunSimpleContainerExtended-detach-" + basename
	start := time.Now()
	cID, _, err := dockerutil.RunSimpleContainerExtended(containerName, &container.Config{
		Image: "busybox:latest",
		Cmd:   []string{"sleep", "30"},
	}, &container.HostConfig{}, false, 0)
	require.NoError(t, err)
	require.NotEmpty(t, cID)
	t.Cleanup(func() { _ = dockerutil.RemoveContainer(cID) })
	require.Less(t, time.Since(start), 10*time.Second, "detach should return immediately, not wait for container")
	// Container should still be running since we didn't wait.
	info, err := dockerutil.InspectContainer(containerName)
	require.NoError(t, err)
	require.True(t, info.State.Running)

	// A short timeout should expire and return a timeout error for a container that sleeps longer.
	_, _, err = dockerutil.RunSimpleContainerExtended("TestRunSimpleContainerExtended-timeout-"+basename, &container.Config{
		Image: "busybox:latest",
		Cmd:   []string{"sleep", "30"},
	}, &container.HostConfig{}, true, 1*time.Second)
	require.Error(t, err)
	require.Contains(t, err.Error(), "timed out after")
}

// TestGetBoundHostPorts() checks to see that the ports expected
// to be exposed on a container actually are exposed.
func TestGetBoundHostPorts(t *testing.T) {
	assert := asrt.New(t)

	testContainer, err := dockerutil.FindContainerByLabels(map[string]string{
		"com.ddev.site-name":        testContainerName,
		"com.docker.compose.oneoff": "False",
	})
	require.NoError(t, err)
	require.NotNil(t, testContainer)
	ports, err := dockerutil.GetBoundHostPorts(testContainer.ID)
	assert.NoError(err)
	assert.NotNil(ports)
	assert.Equal([]string{"8889", "8890"}, ports)
}

// TestGetRouterNetworkAliases() checks that network aliases can be retrieved from a container
func TestGetRouterNetworkAliases(t *testing.T) {
	assert := asrt.New(t)

	// Test with invalid container ID - should return error
	_, err := dockerutil.GetRouterNetworkAliases("nonexistent-container-id")
	assert.Error(err)

	// Test with a real container - should not error
	// (aliases may be empty if container isn't on ddev_default network)
	testContainer, err := dockerutil.FindContainerByLabels(map[string]string{
		"com.ddev.site-name":        testContainerName,
		"com.docker.compose.oneoff": "False",
	})
	require.NoError(t, err)
	require.NotNil(t, testContainer)
	aliases, err := dockerutil.GetRouterNetworkAliases(testContainer.ID)
	assert.NoError(err)
	assert.NotNil(aliases)
	// The test container may or may not have network aliases, so we just verify
	// the function returns without error and returns a valid (possibly empty) slice
}

// TestUpdateContainerNetworkAliasesKeepsAddress checks that new aliases don't
// change the container's address, even when Docker would now assign another one.
// Docker Desktop on Windows stops forwarding published ports when it changes.
func TestUpdateContainerNetworkAliasesKeepsAddress(t *testing.T) {
	if dockerutil.IsAppleContainer() {
		t.Skip("Skipping: socktainer doesn't list aliases added by network connect, see https://github.com/ddev/ddev/issues/9207")
	}
	ctx, apiClient, err := dockerutil.GetDockerClient()
	require.NoError(t, err)

	netName := "ddev-" + strings.ToLower(t.Name()) + "-" + strings.ToLower(util.RandString(6))
	require.NoError(t, dockerutil.EnsureNetwork(netName, client.NetworkCreateOptions{Driver: "bridge", Labels: map[string]string{"com.ddev.platform": "ddev"}}))
	t.Cleanup(func() { _ = dockerutil.RemoveNetwork(netName) })

	// The first container takes the lowest address, and removing it frees that address.
	ids := make([]string, 2)
	for i := range ids {
		id, _, err := dockerutil.RunSimpleContainerExtended(fmt.Sprintf("%s-%d", netName, i),
			&container.Config{Image: versionconstants.UtilitiesImage, Cmd: []string{"sleep", "300"}},
			&container.HostConfig{NetworkMode: container.NetworkMode(netName)}, false, 0)
		require.NoError(t, err)
		t.Cleanup(func() { _ = dockerutil.RemoveContainer(id) })
		ids[i] = id
	}
	endpoint := func() *network.EndpointSettings {
		info, err := apiClient.ContainerInspect(ctx, ids[1], client.ContainerInspectOptions{})
		require.NoError(t, err)
		require.Contains(t, info.Container.NetworkSettings.Networks, netName)
		return info.Container.NetworkSettings.Networks[netName]
	}
	before := endpoint().IPAddress
	require.NoError(t, dockerutil.RemoveContainer(ids[0]))

	require.NoError(t, dockerutil.UpdateContainerNetworkAliases(ids[1], netName, []string{"new-alias"}))
	after := endpoint()
	require.Equal(t, before, after.IPAddress)
	require.Contains(t, after.Aliases, "new-alias")
}

// TestDockerExec() checks docker.Exec()
func TestDockerExec(t *testing.T) {
	assert := asrt.New(t)
	ctx, apiClient, err := dockerutil.GetDockerClient()
	if err != nil {
		t.Fatalf("Could not get docker client: %v", err)
	}

	id, _, err := dockerutil.RunSimpleContainer(versionconstants.UtilitiesImage, "", []string{"tail", "-f", "/dev/null"}, nil, nil, nil, "0", false, true, nil, nil, nil)
	assert.NoError(err)

	t.Cleanup(func() {
		_, err = apiClient.ContainerRemove(ctx, id, client.ContainerRemoveOptions{Force: true})
		assert.NoError(err)
	})

	stdout, _, err := dockerutil.Exec(id, "ls /etc", "")
	assert.NoError(err)
	assert.Contains(stdout, "group\nhostname")

	_, stderr, err := dockerutil.Exec(id, "ls /nothingthere", "")
	assert.Error(err)
	assert.Contains(stderr, "No such file or directory")
}

// TestCopyIntoContainer makes sure CopyIntoContainer copies a local file or directory into a specified
// path in container
func TestCopyIntoContainer(t *testing.T) {
	assert := asrt.New(t)
	pwd, _ := os.Getwd()

	cid, err := dockerutil.FindContainerByName(testContainerName)
	require.NoError(t, err)
	require.NotNil(t, cid)

	uid, _, _ := dockerutil.GetContainerUser()
	targetDir, _, err := dockerutil.Exec(cid.ID, "mktemp -d", uid)
	require.NoError(t, err)
	targetDir = strings.Trim(targetDir, "\n")

	err = dockerutil.CopyIntoContainer(filepath.Join(pwd, "testdata", t.Name()), testContainerName, targetDir, "")
	require.NoError(t, err)

	out, _, err := dockerutil.Exec(cid.ID, fmt.Sprintf(`bash -c "cd %s && ls -R * .test.sh && ./.test.sh"`, targetDir), uid)
	require.NoError(t, err)
	assert.Equal(`.test.sh
root.txt

subdir1:
subdir1.txt
hi this is a test file
`, out)

	// Now try a file
	err = dockerutil.CopyIntoContainer(filepath.Join(pwd, "testdata", t.Name(), "root.txt"), testContainerName, "/tmp", "")
	require.NoError(t, err)

	out, _, err = dockerutil.Exec(cid.ID, `cat /tmp/root.txt`, uid)
	require.NoError(t, err)
	assert.Equal("root.txt here\n", out)
}

// TestCopyFromContainer makes sure CopyFromContainer copies a container into a specified
// local directory
func TestCopyFromContainer(t *testing.T) {
	assert := asrt.New(t)
	containerSourceDir := "/etc/skel"
	containerExpectedFile := ".bashrc"
	cid, err := dockerutil.FindContainerByName(testContainerName)
	require.NoError(t, err)
	require.NotNil(t, cid)

	targetDir := testcommon.CreateTmpDir(t.Name())
	require.NoError(t, err)

	err = dockerutil.CopyFromContainer(testContainerName, containerSourceDir, targetDir)
	require.NoError(t, err)

	assert.FileExists(filepath.Join(targetDir, path.Base(containerSourceDir), containerExpectedFile)) //nolint:forbidigo // container path
}
