package ddevapp

import (
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	composeTypes "github.com/compose-spec/compose-go/v2/types"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/netutil"
	"github.com/ddev/ddev/pkg/versionconstants"
	"github.com/moby/moby/api/types/network"
	"github.com/stretchr/testify/require"
)

func TestHasUnspecifiedHostPort(t *testing.T) {
	require.True(t, hasUnspecifiedHostPort("0"))
	require.True(t, hasUnspecifiedHostPort(""))
	require.False(t, hasUnspecifiedHostPort("12345"))
}

func TestComposeBindMounts(t *testing.T) {
	project := &composeTypes.Project{
		Services: composeTypes.Services{
			"web": {
				Volumes: []composeTypes.ServiceVolumeConfig{
					{Type: composeTypes.VolumeTypeVolume, Source: "ddev-config", Target: "/mnt/ddev_config"},
					{Type: composeTypes.VolumeTypeBind, Source: "/project/.ddev", Target: "/mnt/ddev_config"},
				},
				Secrets: []composeTypes.ServiceSecretConfig{{Source: "from-file"}, {Source: "from-env"}},
			},
			"db": {
				Configs: []composeTypes.ServiceConfigObjConfig{{Source: "my-cnf"}},
			},
		},
		Secrets: composeTypes.Secrets{
			"from-file": {File: "/project/.ddev/secret.txt"},
			"from-env":  {Environment: "SECRET"},
		},
		Configs: composeTypes.Configs{
			"my-cnf": {File: "/project/.ddev/my.cnf"},
		},
	}
	require.Equal(t, []string{
		"db: config my-cnf from /project/.ddev/my.cnf",
		"web: /project/.ddev:/mnt/ddev_config",
		"web: secret from-file from /project/.ddev/secret.txt",
	}, composeBindMounts(project))
	require.Empty(t, composeBindMounts(&composeTypes.Project{}))
}

// TestFixupComposeYamlAssignsUnspecifiedHostPorts checks that both ways of
// leaving the host port empty end up with a port from DDEV's range.
func TestFixupComposeYamlAssignsUnspecifiedHostPorts(t *testing.T) {
	if !dockerutil.CanCheckHostPortsLocally() {
		t.Skip("DDEV leaves host port choice to the engine here")
	}
	app, err := NewApp(t.TempDir(), true)
	require.NoError(t, err)

	project := &composeTypes.Project{
		Networks: composeTypes.Networks{},
		Services: composeTypes.Services{
			"hostport-test": {
				Name:        "hostport-test",
				Networks:    map[string]*composeTypes.ServiceNetworkConfig{},
				Environment: composeTypes.MappingWithEquals{},
				Ports: []composeTypes.ServicePortConfig{
					{Target: 80, Protocol: "tcp"},
					{Target: 81, Protocol: "tcp", Published: "0"},
					{Target: 82, Protocol: "tcp", Published: "23456"},
				},
			},
		},
	}
	project, err = fixupComposeYaml(project, app)
	require.NoError(t, err)

	ports := project.Services["hostport-test"].Ports
	for _, p := range ports[:2] {
		published, err := strconv.Atoi(p.Published)
		require.NoError(t, err, "target %d should have a numeric host port, got %q", p.Target, p.Published)
		require.GreaterOrEqual(t, published, MinHostPort)
		require.LessOrEqual(t, published, MaxHostPort)
	}
	require.NotEqual(t, ports[0].Published, ports[1].Published)
	require.Equal(t, "23456", ports[2].Published)
}

// TestFixupComposeYamlDdevConfigVolume checks that with no_bind_mounts a bind
// mount of the project .ddev directory becomes the ddev-config volume.
func TestFixupComposeYamlDdevConfigVolume(t *testing.T) {
	origNoBindMounts := globalconfig.DdevGlobalConfig.NoBindMounts
	t.Cleanup(func() { globalconfig.DdevGlobalConfig.NoBindMounts = origNoBindMounts })
	app, err := NewApp(t.TempDir(), true)
	require.NoError(t, err)

	binds := []composeTypes.ServiceVolumeConfig{
		{Type: composeTypes.VolumeTypeBind, Source: app.AppConfDir(), Target: "/mnt/ddev_config", ReadOnly: true},
		{Type: composeTypes.VolumeTypeBind, Source: app.AppConfDir() + "/", Target: "/mnt/rw"},
		{Type: composeTypes.VolumeTypeBind, Source: filepath.Join(app.AppConfDir(), "varnish"), Target: "/etc/varnish"},
	}
	expectedBinds := slices.Clone(binds)
	if dockerutil.IsSELinux() {
		for i := range expectedBinds {
			expectedBinds[i].Bind = &composeTypes.ServiceVolumeBind{SELinux: composeTypes.SELinuxShared, CreateHostPath: true}
		}
	}
	for _, noBindMounts := range []bool{false, true} {
		globalconfig.DdevGlobalConfig.NoBindMounts = noBindMounts
		project := &composeTypes.Project{
			Networks: composeTypes.Networks{},
			Services: composeTypes.Services{
				"addon": {
					Name:        "addon",
					Networks:    map[string]*composeTypes.ServiceNetworkConfig{},
					Environment: composeTypes.MappingWithEquals{},
					Volumes:     slices.Clone(binds),
				},
			},
		}
		project, err = fixupComposeYaml(project, app)
		require.NoError(t, err)

		volumes := project.Services["addon"].Volumes
		if !noBindMounts {
			require.Equal(t, expectedBinds, volumes)
			continue
		}
		require.Equal(t, []composeTypes.ServiceVolumeConfig{
			{Type: composeTypes.VolumeTypeVolume, Source: "ddev-config", Target: "/mnt/ddev_config", ReadOnly: true},
			{Type: composeTypes.VolumeTypeVolume, Source: "ddev-config", Target: "/mnt/rw"},
			expectedBinds[2],
		}, volumes)
		require.Equal(t, []string{"addon: " + binds[2].Source + ":/etc/varnish"}, composeBindMounts(project))
	}
}

// TestExistingContainerHostPortStopped checks that a stopped container's stored
// host port is reused while free and dropped once something else holds it.
func TestExistingContainerHostPortStopped(t *testing.T) {
	app, err := NewApp(t.TempDir(), true)
	require.NoError(t, err)
	a := newHostPortAllocator(app)
	if !a.localPorts {
		t.Skip("DDEV leaves host port choice to the engine here")
	}

	hostIP := "127.0.0.1"
	port := netutil.AllocateHostPort(hostIP, MinHostPort, MaxHostPort, nil)
	require.NotEmpty(t, port)
	labels := map[string]string{
		"com.ddev.site-name":         app.GetName(),
		"com.docker.compose.service": "web",
		"com.docker.compose.oneoff":  "False",
	}
	portBindings := network.PortMap{
		network.MustParsePort("80/tcp"): {{HostIP: netip.MustParseAddr(hostIP), HostPort: port}},
	}
	containerID, _, err := dockerutil.RunSimpleContainer(versionconstants.UtilitiesImage, "TestExistingContainerHostPortStopped-"+app.GetName(), []string{"true"}, nil, nil, nil, "", false, false, labels, portBindings, &dockerutil.NoHealthCheck)
	t.Cleanup(func() {
		_ = dockerutil.RemoveContainer(containerID)
	})
	require.NoError(t, err)
	// Some providers, such as OrbStack, release the host port a few hundred
	// milliseconds after the container exits.
	portNum, err := strconv.Atoi(port)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		return netutil.IsHostPortFree(hostIP, portNum)
	}, 5*time.Second, 100*time.Millisecond, "host port %s still bound after the container exited", port)

	p := composeTypes.ServicePortConfig{Target: 80, Protocol: "tcp", HostIP: hostIP}
	require.Equal(t, port, a.existingContainerHostPort("web", p))

	l, err := net.Listen("tcp", net.JoinHostPort(hostIP, port))
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = l.Close()
	})
	require.Empty(t, a.existingContainerHostPort("web", p))
}

func TestInjectDdevLabelsInvalidXDdev(t *testing.T) {
	project, err := dockerutil.CreateComposeProject(`
name: ddev-acme
services:
  omitted:
    image: busybox:1.36
    x-ddev:
      omit-ddev-labels: true
      pull-images: busybox:1.36
`)
	require.NoError(t, err)
	injectDdevLabels(project, &DdevApp{Name: "acme"})
	require.NotContains(t, project.Services["omitted"].Labels, "com.ddev.site-name")
}

func TestReadDockerComposeYAMLKeepsParsedFile(t *testing.T) {
	app := &DdevApp{AppRoot: t.TempDir()}
	write := func(image string) {
		require.NoError(t, os.WriteFile(app.DockerComposeFullRenderedYAMLPath(), []byte("name: ddev-acme\nservices:\n  web:\n    image: "+image+"\n"), 0o644))
	}
	require.NoError(t, os.MkdirAll(app.GetConfigPath(""), 0o755))
	write("first")
	require.NoError(t, app.ReadDockerComposeYAML())
	first := app.ComposeYaml
	first.Services["web"] = composeTypes.ServiceConfig{Image: "changed"}

	require.NoError(t, app.ReadDockerComposeYAML())
	require.NotSame(t, first, app.ComposeYaml)
	require.Equal(t, "first", app.ComposeYaml.Services["web"].Image)

	write("second")
	require.NoError(t, app.ReadDockerComposeYAML())
	require.Equal(t, "second", app.ComposeYaml.Services["web"].Image)
}
