package ddevapp_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/testcommon"
	"github.com/ddev/ddev/pkg/util"
	"github.com/ddev/ddev/pkg/versionconstants"
	asrt "github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGetXDdevExtension tests the GetXDdevExtension method of the ddevapp.App struct.
func TestGetXDdevExtension(t *testing.T) {
	assert := asrt.New(t)

	app := &ddevapp.DdevApp{}

	// Create a minimal compose YAML with x-ddev extensions
	composeYAML := `
name: test-project
services:
  web:
    image: ddev/ddev-utilities
    x-ddev:
      describe-url-port: |
        web
        description
      describe-info: "web info"
  db:
    image: ddev/ddev-utilities
    x-ddev:
      ssh-shell: "  /bin/zsh  "
      describe-info: "  db info with spaces  "
  custom:
    image: ddev/ddev-utilities
    x-ddev:
      ssh-shell: fish
  devilbox:
    image: ddev/ddev-utilities
    x-ddev:
      container-user: "  devilbox  "
  no-shell:
    image: ddev/ddev-utilities
    x-ddev:
      describe-info: "has info but no shell"
  no-extension:
    image: ddev/ddev-utilities
  omit-ddev-labels:
    image: ddev/ddev-utilities
    x-ddev:
      omit-ddev-labels: true
  with-others:
    image: ddev/ddev-utilities
    x-ddev:
      describe-info: "has other fields"
  pull-images:
    image: ddev/ddev-utilities
    x-ddev:
      pull-images:
        - "  busybox:1.36  "
        - alpine:3.20
  pull-images-scalar:
    image: ddev/ddev-utilities
    x-ddev:
      pull-images: busybox:1.36
`

	project, err := dockerutil.CreateComposeProject(composeYAML)
	require.NoError(t, err)
	app.ComposeYaml = project

	// Test web service
	t.Run("web service with shell", func(t *testing.T) {
		xDdev := app.GetXDdevExtension("web")
		assert.Equal("web info", xDdev.DescribeInfo)
		assert.Equal("web\ndescription", xDdev.DescribeURLPort)
		assert.Equal("bash", xDdev.SSHShell)
	})

	// Test db service (overrides custom shell)
	t.Run("db service defaults to bash", func(t *testing.T) {
		xDdev := app.GetXDdevExtension("db")
		assert.Equal("db info with spaces\nShell: /bin/zsh", xDdev.DescribeInfo)
		assert.Equal("", xDdev.DescribeURLPort)
		assert.Equal("/bin/zsh", xDdev.SSHShell)
	})

	// Test custom service - should use custom shell
	t.Run("custom service with custom shell", func(t *testing.T) {
		xDdev := app.GetXDdevExtension("custom")
		assert.Equal("Shell: fish", xDdev.DescribeInfo)
		assert.Equal("", xDdev.DescribeURLPort)
		assert.Equal("fish", xDdev.SSHShell)
	})

	// Test service with a configured container-user
	t.Run("service with custom container user", func(t *testing.T) {
		xDdev := app.GetXDdevExtension("devilbox")
		assert.Equal("User: devilbox", xDdev.DescribeInfo)
		assert.Equal("devilbox", xDdev.ContainerUser)
	})

	// Test service with no shell - should default to sh
	t.Run("service without shell defaults to sh", func(t *testing.T) {
		xDdev := app.GetXDdevExtension("no-shell")
		assert.Equal("has info but no shell", xDdev.DescribeInfo)
		assert.Equal("", xDdev.DescribeURLPort)
		assert.Equal("sh", xDdev.SSHShell)
	})

	// Test service with no x-ddev extension - should default to sh
	t.Run("service without x-ddev extension", func(t *testing.T) {
		xDdev := app.GetXDdevExtension("no-extension")
		assert.Equal("", xDdev.DescribeInfo)
		assert.Equal("", xDdev.DescribeURLPort)
		assert.Equal("sh", xDdev.SSHShell)
		assert.Equal("", xDdev.ContainerUser)
		assert.False(xDdev.OmitDdevLabels)
	})

	// Test service with omit-ddev-labels: true
	t.Run("service with omit-ddev-labels true", func(t *testing.T) {
		xDdev := app.GetXDdevExtension("omit-ddev-labels")
		assert.True(xDdev.OmitDdevLabels)
	})

	// Test service with other x-ddev fields but no omit-ddev-labels
	t.Run("service without omit-ddev-labels defaults to false", func(t *testing.T) {
		xDdev := app.GetXDdevExtension("with-others")
		assert.False(xDdev.OmitDdevLabels)
	})

	t.Run("service with pull-images", func(t *testing.T) {
		require.Equal(t, []string{"busybox:1.36", "alpine:3.20"}, app.GetXDdevExtension("pull-images").PullImages)
		require.Empty(t, app.GetXDdevExtension("with-others").PullImages)

		restoreErr := util.CaptureUserErr()
		require.Empty(t, app.GetXDdevExtension("pull-images-scalar").PullImages)
		require.Contains(t, restoreErr(), "Invalid x-ddev in service pull-images-scalar")
	})

	// Test non-existent service
	t.Run("non-existent service", func(t *testing.T) {
		xDdev := app.GetXDdevExtension("nonexistent")
		assert.Equal("", xDdev.DescribeInfo)
		assert.Equal("", xDdev.DescribeURLPort)
		assert.Equal("sh", xDdev.SSHShell)
	})

	// Test with nil ComposeYaml
	t.Run("nil ComposeYaml", func(t *testing.T) {
		app.ComposeYaml = nil
		// web service should still default to bash even with nil ComposeYaml
		xDdev := app.GetXDdevExtension("web")
		assert.Equal("", xDdev.DescribeInfo)
		assert.Equal("", xDdev.DescribeURLPort)
		assert.Equal("bash", xDdev.SSHShell)
		// non-web/db service should default to sh
		xDdev = app.GetXDdevExtension("custom")
		assert.Equal("", xDdev.DescribeInfo)
		assert.Equal("", xDdev.DescribeURLPort)
		assert.Equal("sh", xDdev.SSHShell)
	})
}

// TestMultipleComposeFiles checks to see if a set of docker-compose files gets
// properly loaded in the right order, with .ddev/.ddev-docker-compose*yaml first and
// with docker-compose.override.yaml last.
func TestMultipleComposeFiles(t *testing.T) {
	// Set up tests and give ourselves a working directory.
	assert := asrt.New(t)
	pwd, _ := os.Getwd()

	testDir := testcommon.CreateTmpDir(t.Name())
	//_ = os.Chdir(testDir)
	defer testcommon.CleanupDir(testDir)
	defer testcommon.Chdir(testDir)()

	err := fileutil.CopyDir(filepath.Join(pwd, "testdata", t.Name(), ".ddev"), filepath.Join(testDir, ".ddev"))
	assert.NoError(err)

	// Make sure that valid yaml files get properly loaded in the proper order
	app, err := ddevapp.NewApp(testDir, true)
	assert.NoError(err)
	_ = app.DockerEnv()

	//nolint: errcheck
	defer app.Stop(true, false)

	err = app.WriteConfig()
	assert.NoError(err)
	_, err = app.ReadConfig(true)
	require.NoError(t, err)
	err = app.WriteDockerComposeYAML()
	require.NoError(t, err)

	app, err = ddevapp.NewApp(testDir, true)
	assert.NoError(err)
	//nolint: errcheck
	defer app.Stop(true, false)

	desc, err := app.Describe(false)
	assert.NoError(err)
	_ = desc

	files, err := app.ComposeFiles()
	assert.NoError(err)
	require.NotEmpty(t, files)
	assert.Equal(4, len(files))
	require.Equal(t, app.GetConfigPath(".ddev-docker-compose-base.yaml"), files[0])
	require.Equal(t, app.GetConfigPath("docker-compose.override.yaml"), files[len(files)-1])

	require.NotEmpty(t, app.ComposeYaml)
	require.NotEmpty(t, app.ComposeYaml.Services)
	require.NotEmpty(t, app.ComposeYaml.Networks)
	require.NotEmpty(t, app.ComposeYaml.Volumes)

	webService, ok := app.ComposeYaml.Services["web"]
	require.True(t, ok, "web service not found in app.ComposeYaml.Services")
	// Verify that the env var DUMMY_BASE got set by docker-compose.override.yaml
	// The docker-compose.override should have won with the value of DUMMY_BASE
	require.NotNil(t, webService.Environment["DUMMY_BASE"])
	assert.Equal("override", *webService.Environment["DUMMY_BASE"])
	// But each of the DUMMY_COMPOSE_ONE/TWO/OVERRIDE which are unique
	// should come through fine.
	require.NotNil(t, webService.Environment["DUMMY_COMPOSE_ONE"])
	assert.Equal("1", *webService.Environment["DUMMY_COMPOSE_ONE"])
	require.NotNil(t, webService.Environment["DUMMY_COMPOSE_TWO"])
	assert.Equal("2", *webService.Environment["DUMMY_COMPOSE_TWO"])
	require.NotNil(t, webService.Environment["DUMMY_COMPOSE_OVERRIDE"])
	assert.Equal("override", *webService.Environment["DUMMY_COMPOSE_OVERRIDE"])

	_, err = app.ComposeFiles()
	assert.NoError(err)
}

// TestFixupComposeYaml verifies that the fixupComposeYaml function properly applies
// required DDEV configurations to all services in the compose project.
func TestFixupComposeYaml(t *testing.T) {
	assert := asrt.New(t)
	pwd, _ := os.Getwd()

	testDir := testcommon.CreateTmpDir(t.Name())

	t.Cleanup(func() {
		testcommon.CleanupDir(testDir)
	})

	defer testcommon.Chdir(testDir)()

	err := fileutil.CopyDir(filepath.Join(pwd, "testdata", t.Name(), ".ddev"), filepath.Join(testDir, ".ddev"))
	require.NoError(t, err)

	app, err := ddevapp.NewApp(testDir, true)
	require.NoError(t, err)
	_ = app.DockerEnv()

	t.Cleanup(func() {
		err := app.Stop(true, false)
		assert.NoError(err)
	})

	err = app.WriteConfig()
	require.NoError(t, err)

	_, err = app.ReadConfig(true)
	require.NoError(t, err)

	err = app.WriteDockerComposeYAML()
	require.NoError(t, err)

	app, err = ddevapp.NewApp(testDir, true)
	require.NoError(t, err)

	require.NotEmpty(t, app.ComposeYaml)
	require.NotEmpty(t, app.ComposeYaml.Services)

	expectedServices := []string{"web", "db", "dummy1", "dummy2", "dummy3", "dummy4", "dummy5"}
	for _, serviceName := range expectedServices {
		_, ok := app.ComposeYaml.Services[serviceName]
		require.True(t, ok, "%s service not found in app.ComposeYaml.Services", serviceName)
	}

	// dummy1 sets its own container_name; dummy4 is scaled and sets its own hostname.
	for _, serviceName := range []string{"web", "db", "dummy1", "dummy2", "dummy3"} {
		service := app.ComposeYaml.Services[serviceName]
		require.Equal(t, ddevapp.GetContainerName(app, serviceName), service.ContainerName, "service %s container_name", serviceName)
		require.Equal(t, app.Name+"-"+serviceName, service.Hostname, "service %s hostname", serviceName)
	}
	require.Empty(t, app.ComposeYaml.Services["dummy4"].ContainerName)
	require.Equal(t, "custom-hostname", app.ComposeYaml.Services["dummy4"].Hostname)

	webService := app.ComposeYaml.Services["web"]
	// Short service names stay on the project network; dummy1 asks for its alias on ddev_default.
	for _, serviceName := range []string{"web", "db", "dummy2", "dummy3", "dummy4"} {
		ddevNet := app.ComposeYaml.Services[serviceName].Networks["ddev_default"]
		require.NotNil(t, ddevNet, "service %s ddev_default", serviceName)
		require.False(t, ddevNet.ServiceNameAliasEnabled(), "service %s should have no service-name alias on ddev_default", serviceName)
	}
	require.True(t, app.ComposeYaml.Services["dummy1"].Networks["ddev_default"].ServiceNameAliasEnabled())
	require.Empty(t, app.ComposeYaml.Services["dummy5"].Networks, "dummy5 uses network_mode, so it has no networks")
	require.NotNil(t, webService.Networks["default"])
	assert.Equal(1, webService.Networks["default"].Priority)
	require.NotNil(t, webService.Networks["dummy"])
	assert.Equal(2, webService.Networks["dummy"].Priority)

	// Verify the rootless user handling added by fixupComposeYaml: Docker rootless
	// runs the web service as 0:0 when bind mounts are active (the host user maps
	// to container UID 0), Linux Podman rootless uses userns keep-id (macOS/Windows
	// Podman must not use keep-id due to GID mapping limitations), and every other
	// case keeps the container user. Only the web service is ever forced to 0:0.
	uid, gid, _ := dockerutil.GetContainerUser()
	userGroup := uid + ":" + gid
	switch {
	case dockerutil.IsDockerRootless() && !globalconfig.DdevGlobalConfig.NoBindMounts:
		require.Equal(t, "0:0", webService.User, "web should run as 0:0 on Docker rootless with bind mounts")
	case dockerutil.UseKeepID():
		require.Equal(t, userGroup, webService.User)
		require.Equal(t, "keep-id", webService.UserNSMode, "web should use userns keep-id on Linux Podman rootless")
	default:
		require.Equal(t, userGroup, webService.User)
		require.Empty(t, webService.UserNSMode, "UserNSMode should not be set outside Linux Podman rootless")
	}
	require.Equal(t, userGroup, app.ComposeYaml.Services["db"].User, "only the web service is set to 0:0; db keeps the container user")

	hostDockerInternal := dockerutil.GetHostDockerInternal()

	totalPortsChecked := 0
	buildServicesChecked := 0
	omitLabelServicesChecked := 0
	networkModeServicesChecked := 0
	for serviceName, service := range app.ComposeYaml.Services {
		t.Run("service_"+serviceName, func(t *testing.T) {
			if serviceName == "dummy5" {
				networkModeServicesChecked++
				require.Empty(t, service.Networks, "service %s with network_mode should have no networks", serviceName)
				require.NotContains(t, service.ExtraHosts, "host.docker.internal", "service %s shares a network namespace, so can't have extra_hosts", serviceName)
				return
			}
			require.Contains(t, service.Networks, "ddev_default", "service %s missing ddev_default network", serviceName)
			require.Contains(t, service.Networks, "default", "service %s missing default network", serviceName)

			require.NotNil(t, service.Environment["HOST_DOCKER_INTERNAL_IP"], "service %s missing HOST_DOCKER_INTERNAL_IP", serviceName)
			require.Equal(t, hostDockerInternal.IPAddress, *service.Environment["HOST_DOCKER_INTERNAL_IP"], "service %s HOST_DOCKER_INTERNAL_IP value incorrect", serviceName)

			if hostDockerInternal.ExtraHost != "" {
				require.NotNil(t, service.ExtraHosts, "service %s missing ExtraHosts", serviceName)
				require.Contains(t, service.ExtraHosts, "host.docker.internal", "service %s missing host.docker.internal in ExtraHosts", serviceName)
				require.Contains(t, service.ExtraHosts["host.docker.internal"], hostDockerInternal.ExtraHost, "service %s host.docker.internal should contain %s", serviceName, hostDockerInternal.ExtraHost)
			}

			for portIndex, port := range service.Ports {
				totalPortsChecked++
				require.Equal(t, "127.0.0.1", port.HostIP, "service %s port %d should have HostIP set to 127.0.0.1", serviceName, portIndex)
			}

			if serviceName == "dummy3" {
				omitLabelServicesChecked++
				for k := range ddevapp.GetDdevLabels(app) {
					require.NotContains(t, service.Labels, k, "service %s should not have label %s", serviceName, k)
				}
				if service.Build != nil {
					for k := range ddevapp.GetDdevLabels(app) {
						require.NotContains(t, service.Build.Labels, k, "service %s build should not have label %s", serviceName, k)
					}
				}
				return
			}

			for k, v := range ddevapp.GetDdevLabels(app) {
				require.Contains(t, service.Labels, k, "service %s missing label %s", serviceName, k)
				require.Equal(t, v, service.Labels[k], "service %s label %s value incorrect", serviceName, k)
			}

			if service.Build != nil {
				buildServicesChecked++
				for k, v := range ddevapp.GetDdevLabels(app) {
					require.Contains(t, service.Build.Labels, k, "service %s build missing label %s", serviceName, k)
					require.Equal(t, v, service.Build.Labels[k], "service %s build label %s value incorrect", serviceName, k)
				}
			}
		})
	}
	require.Positive(t, buildServicesChecked, "build label check never ran")
	require.Positive(t, totalPortsChecked, "port HostIP check never ran")
	require.Positive(t, omitLabelServicesChecked, "omit-ddev-labels check never ran")
	require.Positive(t, networkModeServicesChecked, "network_mode check never ran")

	hasPort12345 := false
	for _, port := range webService.Ports {
		if port.Target == 12345 {
			hasPort12345 = true
			break
		}
	}
	require.True(t, hasPort12345, "no port with Target 12345 found in web service")

	// Test network configurations
	networkTests := []struct {
		key      string
		name     string
		external bool
		label    string
	}{
		{"ddev_default", "ddev_default", true, ""},
		{"default", app.GetDefaultNetworkName(), false, "com.ddev.platform"},
		{"dummy", "dummy_name", false, "com.ddev.platform"},
	}

	require.Len(t, app.ComposeYaml.Networks, 3)

	for _, networkTest := range networkTests {
		t.Run("network_"+networkTest.key, func(t *testing.T) {
			network, exists := app.ComposeYaml.Networks[networkTest.key]
			require.True(t, exists, "network %s not found", networkTest.key)
			assert.Equal(networkTest.name, network.Name, "unexpected name for %s", networkTest.key)
			assert.Equal(networkTest.external, bool(network.External), "unexpected external for %s", networkTest.key)

			if networkTest.label != "" {
				require.NotNil(t, network.Labels, "labels missing for %s", networkTest.key)
				_, hasLabel := network.Labels[networkTest.label]
				assert.True(hasLabel, "%s label missing for %s", networkTest.label, networkTest.key)
			}
		})
	}
}

// TestGetDdevLabels verifies that GetDdevLabels returns the correct labels
// for both global (nil app) and project-specific contexts.
func TestGetDdevLabels(t *testing.T) {
	// nil app: only global labels, no project-specific keys
	labels := ddevapp.GetDdevLabels(nil)
	require.Contains(t, labels, "com.ddev.platform")
	require.Equal(t, "ddev", labels["com.ddev.platform"])
	require.Contains(t, labels, "com.ddev.site-name")
	require.Equal(t, "", labels["com.ddev.site-name"])
	require.Contains(t, labels, "com.ddev.webtag")
	require.Equal(t, versionconstants.WebTag, labels["com.ddev.webtag"])
	require.NotContains(t, labels, "com.ddev.app-type")
	require.NotContains(t, labels, "com.ddev.approot")

	// with app: project-specific labels are added/overridden
	app := &ddevapp.DdevApp{Name: "mysite", Type: "php", AppRoot: "/tmp/mysite"}
	labels = ddevapp.GetDdevLabels(app)
	require.Contains(t, labels, "com.ddev.platform")
	require.Equal(t, "ddev", labels["com.ddev.platform"])
	require.Contains(t, labels, "com.ddev.site-name")
	require.Equal(t, "mysite", labels["com.ddev.site-name"])
	require.Contains(t, labels, "com.ddev.app-type")
	require.Equal(t, "php", labels["com.ddev.app-type"])
	require.Contains(t, labels, "com.ddev.approot")
	require.Equal(t, "/tmp/mysite", labels["com.ddev.approot"])
	require.Contains(t, labels, "com.ddev.webtag")
	require.Equal(t, versionconstants.WebTag, labels["com.ddev.webtag"])
}

// TestFindServiceImages checks which images FindServiceImages returns for each
// kind of service, and the platform each has to be pulled for.
func TestFindServiceImages(t *testing.T) {
	app := &ddevapp.DdevApp{Name: "proj"}
	project, err := dockerutil.CreateComposeProject(`
name: test-project
services:
  web:
    image: example/web:1-proj-built
    build:
      context: .
  plain:
    image: example/plain:1
  web-worker:
    image: example/web:1-proj-built
  pinned:
    image: example/pinned:1
    platform: linux/amd64
  built:
    image: example/built:1-proj-built
    build:
      context: .
      platforms:
        - linux/s390x
  multi:
    image: example/multi:1-proj-built
    build:
      context: .
      platforms:
        - linux/amd64
        - linux/arm64
  foreign:
    image: example/foreign:1-proj-built
    build:
      context: .
      platforms:
        - linux/s390x
        - linux/ppc64le
  qualified:
    image: example/qualified:1-proj-qualified-built
    build:
      context: .
  other-qualifier:
    image: example/other:1-proj-qualified-built
    build:
      context: .
  untagged-base:
    image: ddev-proj-untagged-base-built
    build:
      context: .
  local-tag:
    image: example/local:1
    build:
      context: .
  no-image:
    build:
      context: .
    x-ddev:
      pull-images:
        - ${FIND_SERVICE_IMAGES_BASE:-example/pull:1}
        - " example/pull-extra:1 "
  pull-pinned:
    image: example/pull-pinned:1-proj-built
    platform: linux/arm64
    build:
      context: .
    x-ddev:
      pull-images:
        - example/pull-pinned:1
        - example/pull-pinned-extra:1
  image-and-pull:
    image: example/image:1
    x-ddev:
      pull-images:
        - example/image-extra:1
`)
	require.NoError(t, err)
	app.ComposeYaml = project

	images, err := app.FindAllImages()
	require.NoError(t, err)
	platforms := map[string]string{}
	for _, image := range images {
		platforms[image.Image] = image.Platform
	}
	require.Len(t, images, len(platforms), "an image is listed twice: %v", images)
	require.Equal(t, map[string]string{
		"example/web:1":               "",
		"example/plain:1":             "",
		"example/pinned:1":            "linux/amd64",
		"example/built:1":             "linux/s390x",
		"example/multi:1":             "",
		"example/foreign:1":           "linux/s390x",
		"example/qualified:1":         "",
		"example/pull:1":              "",
		"example/pull-extra:1":        "",
		"example/pull-pinned:1":       "linux/arm64",
		"example/pull-pinned-extra:1": "linux/arm64",
		"example/image:1":             "",
		"example/image-extra:1":       "",
	}, platforms)

	images, err = app.FindServiceImages([]string{"no-image", "local-tag"})
	require.NoError(t, err)
	var names []string
	for _, image := range images {
		names = append(names, image.Image)
	}
	require.ElementsMatch(t, []string{"example/pull:1", "example/pull-extra:1"}, names)
}

// TestDefaultUmask checks that exec processes don't inherit umask 0000 from
// dockerd, in any service, and that a service can still set its own umask.
func TestDefaultUmask(t *testing.T) {
	if err := dockerutil.CheckDockerVersion(dockerutil.DockerVersionMatrix{APIVersion: "1.56", Version: "29.8"}); err != nil {
		t.Skip("Skipping because the Docker provider does not support the umask option")
	}

	site := TestSites[0]
	app := &ddevapp.DdevApp{}
	testcommon.ClearDockerEnv()
	require.NoError(t, app.Init(site.Dir))

	composeFile := app.GetConfigPath("docker-compose.umask.yaml")
	t.Cleanup(func() {
		_ = app.Stop(true, false)
		_ = os.Remove(composeFile)
		_ = os.RemoveAll(app.GetConfigPath("db_snapshots"))
	})
	require.NoError(t, os.WriteFile(composeFile, []byte(`services:
  umask-default:
    image: busybox:stable
    command: sleep 3600
  umask-custom:
    image: busybox:stable
    command: sleep 3600
    umask: 0027
`), 0644))
	require.NoError(t, app.Start())

	for service, expected := range map[string]string{
		"web":           "0022",
		"db":            "0022",
		"umask-default": "0022",
		"umask-custom":  "0027",
	} {
		out, stderr, err := app.Exec(&ddevapp.ExecOpts{Service: service, Cmd: "umask"})
		require.NoError(t, err, "service=%s stderr=%s", service, stderr)
		require.Equal(t, expected, strings.TrimSpace(out), "service=%s", service)
	}

	// Windows does not report the container's file mode
	if nodeps.IsWindows() {
		return
	}
	name, err := app.Snapshot(t.Name(), false)
	require.NoError(t, err)
	file, err := ddevapp.GetSnapshotFileFromName(name, app)
	require.NoError(t, err)
	info, err := os.Stat(app.GetConfigPath(filepath.Join("db_snapshots", file)))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0644), info.Mode().Perm())
}
