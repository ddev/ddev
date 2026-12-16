package dockerutil_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/testcommon"
	"github.com/docker/cli/cli"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
)

// TestNetworkDuplicates makes sure that Docker network duplicates
// are deleted successfully with DDEV
// See https://github.com/ddev/ddev/pull/5508
// Note: duplicate networks cannot be created with Docker >= 25.x.x
// See https://github.com/moby/moby/pull/46251
func TestNetworkDuplicates(t *testing.T) {
	if dockerutil.IsAppleContainer() {
		t.Skip("Skipping: socktainer rejects network names with uppercase letters, https://github.com/socktainer/socktainer/issues/498")
	}
	ctx, apiClient, err := dockerutil.GetDockerClient()
	if err != nil {
		t.Fatalf("Could not get docker client: %v", err)
	}

	// Create two networks with the same name
	networkName := "ddev-" + t.Name() + "_default"

	t.Cleanup(func() {
		err := dockerutil.RemoveNetwork(networkName)
		require.NoError(t, err)

		nets, err := apiClient.NetworkList(ctx, client.NetworkListOptions{})
		require.NoError(t, err)

		// Ensure the network is not in the list
		for _, net := range nets.Items {
			require.NotEqual(t, networkName, net.Name)
		}
	})

	labels := map[string]string{"com.ddev.platform": "ddev"}
	netOptions := client.NetworkCreateOptions{
		Driver:   "bridge",
		Internal: false,
		Labels:   labels,
	}

	// Create the first network
	_, err = apiClient.NetworkCreate(ctx, networkName, netOptions)
	require.NoError(t, err)

	// Create a second network with the same name
	_, errDuplicate := apiClient.NetworkCreate(ctx, networkName, netOptions)

	// Go library docker/docker/client v25+ throws an error,
	// no matter what version of Docker is installed
	require.Error(t, errDuplicate)

	// Check if the network is created
	err = dockerutil.EnsureNetwork(networkName, netOptions)
	require.NoError(t, err)

	// This check would fail if there is a network duplicate
	_, err = apiClient.NetworkInspect(ctx, networkName, client.NetworkInspectOptions{})
	require.NoError(t, err)
}

// TestNetworkAmbiguity tests the behavior and setup of Docker networking.
// There should be no crosstalk between different projects
func TestNetworkAmbiguity(t *testing.T) {
	ensureDdevBin()

	origDir, _ := os.Getwd()

	projects := map[string]string{
		t.Name() + "-app1": testcommon.CreateTmpDir(t.Name() + "-app1"),
		t.Name() + "-app2": testcommon.CreateTmpDir(t.Name() + "-app2"),
	}

	t.Cleanup(func() {
		_ = os.Chdir(origDir)
		for projName, projDir := range projects {
			app, err := ddevapp.GetActiveApp(projName)
			if err == nil {
				_ = app.Stop(true, false)
			}
			_ = os.RemoveAll(projDir)
		}
	})

	// Start a set of projects that contain a simple test container
	// Verify that test is ambiguous or not, with or without `links`
	// Use docker network inspect? Use getent hosts test
	for projName, projDir := range projects {
		// Clean up any existing name conflicts
		app, err := ddevapp.GetActiveApp(projName)
		if err == nil {
			err = app.Stop(true, false)
			require.NoError(t, err)
		}
		// Create new app
		app, err = ddevapp.NewApp(projDir, false)
		require.NoError(t, err)
		app.Type = nodeps.AppTypePHP
		app.Name = projName
		err = app.WriteConfig()
		require.NoError(t, err)
		err = fileutil.CopyFile(filepath.Join(origDir, "testdata", t.Name(), "docker-compose.test.yaml"), app.GetConfigPath("docker-compose.test.yaml"))
		require.NoError(t, err)
		err = app.Start()
		require.NoError(t, err)
	}

	if dockerutil.IsAppleContainer() {
		t.Skip("Skipping the cross-project checks: socktainer resolves service names across networks, so one project's names leak into another, https://github.com/socktainer/socktainer/issues/579")
	}

	// While both projects run, a short service name must resolve to the
	// project's own container, never to the other project's through
	// ddev_default, so users don't need ddev-<project>-db.
	services := []string{"web", "db", "test"}
	owners := map[string]string{}
	for projName := range projects {
		app, err := ddevapp.GetActiveApp(projName)
		require.NoError(t, err)
		for _, s := range services {
			containerAddresses(t, ddevapp.GetContainerName(app, s), owners)
		}
	}
	lookups := []struct{ from, name string }{{"web", "test"}, {"db", "test"}, {"web", "db"}}
	for projName := range projects {
		app, err := ddevapp.GetActiveApp(projName)
		require.NoError(t, err)
		for _, l := range lookups {
			out, _, err := app.Exec(&ddevapp.ExecOpts{
				Service: l.from,
				Cmd:     "getent hosts " + l.name,
			})
			require.NoError(t, err)
			lines := strings.Split(strings.TrimRight(out, "\r\n "), "\n")
			require.Len(t, lines, 1, "%s in %s: getent hosts %s output=%q", l.from, projName, l.name, out)
			ip := strings.Fields(lines[0])[0]
			owner, ok := owners[ip]
			require.True(t, ok, "%s in %s resolved %s to %s, which no project container has; addresses: %v", l.from, projName, l.name, ip, owners)
			want := ddevapp.GetContainerName(app, l.name)
			require.True(t, strings.HasPrefix(owner, want+" "), "%s in %s resolved %s to %s, owned by %s", l.from, projName, l.name, ip, owner)
		}
	}

	// With a project's own "test" stopped, "test" must not resolve to the other
	// project's container through ddev_default (#8390).
	stoppedName := t.Name() + "-app2"
	_, err := exec.RunCommand("docker", []string{"stop", "ddev-" + stoppedName + "-test"})
	require.NoError(t, err)
	app, err := ddevapp.GetActiveApp(stoppedName)
	require.NoError(t, err)
	out, stderr, err := app.Exec(&ddevapp.ExecOpts{RawCmd: []string{"getent", "hosts", "test"}})
	require.Empty(t, strings.Trim(out, "\r\n "), "test resolved to another project's container")
	var statusErr cli.StatusError
	require.ErrorAs(t, err, &statusErr, "getent stderr: %s", stderr)
	require.Equal(t, 2, statusErr.StatusCode, "getent stderr: %s", stderr)
}

// containerAddresses adds each of the container's addresses to owners,
// mapped to "<container> (<network>)".
func containerAddresses(t *testing.T, containerName string, owners map[string]string) {
	t.Helper()
	c, err := dockerutil.InspectContainer(containerName)
	require.NoError(t, err)
	require.NotEmpty(t, c.ID, "container %s not found", containerName)
	require.NotNil(t, c.NetworkSettings, "container %s has no network settings", containerName)
	for name, endpoint := range c.NetworkSettings.Networks {
		if endpoint != nil && endpoint.IPAddress.IsValid() {
			owners[endpoint.IPAddress.String()] = containerName + " (" + name + ")"
		}
	}
}

// TestNetworkAliases tests inter-project connectivity using ddev_default network aliases
// when both projects use the same ports (80/443). This validates the fix for #8110.
// See pkg/ddevapp/router_compose_template.yaml
// This verifies the functionality of https://docs.docker.com/reference/compose-file/services/#aliases
// Related test: TestInternalAndExternalAccessToURL
func TestNetworkAliases(t *testing.T) {
	if dockerutil.IsPodmanRootless() || dockerutil.IsAppleContainer() {
		t.Skip("Skipping: podman rootless and Apple Container cannot bind privileged ports 80/443")
	}
	runNetworkAliasesTest(t, "80", "443", "80", "443")
}

// TestNetworkAliasesDifferentPorts tests inter-project connectivity using ddev_default
// network aliases when the two projects use different HTTP/HTTPS ports.
// app1 uses ports 8080/8443 and app2 uses the default 80/443.
func TestNetworkAliasesDifferentPorts(t *testing.T) {
	if dockerutil.IsPodmanRootless() || dockerutil.IsAppleContainer() {
		t.Skip("Skipping: podman rootless and Apple Container cannot bind privileged ports 80/443")
	}
	runNetworkAliasesTest(t, "8080", "8443", "80", "443")
}

// runNetworkAliasesTest is the shared implementation for TestNetworkAliases and
// TestNetworkAliasesDifferentPorts. app1HTTPPort/app1HTTPSPort are the router ports
// for app1; app2HTTPPort/app2HTTPSPort are for app2.
func runNetworkAliasesTest(t *testing.T, app1HTTPPort, app1HTTPSPort, app2HTTPPort, app2HTTPSPort string) {
	t.Helper()
	origDir, _ := os.Getwd()

	// Create two temporary projects
	projects := map[string]string{
		t.Name() + "-app1": testcommon.CreateTmpDir(t.Name() + "-app1"),
		t.Name() + "-app2": testcommon.CreateTmpDir(t.Name() + "-app2"),
	}

	// Skip early if HTTPS is not available; this test requires it for network alias connectivity
	for _, projDir := range projects {
		checkApp, err := ddevapp.NewApp(projDir, false)
		require.NoError(t, err)
		if checkApp.CanUseHTTPOnly() {
			t.Skip("Skipping: HTTPS not available")
		}
		break
	}

	t.Cleanup(func() {
		_ = os.Chdir(origDir)

		out, _ := exec.RunHostCommand(DdevBin, "list")
		t.Logf("\n=========== output of `ddev list` ==========\n%s\n============\n", out)
		out, _ = exec.RunHostCommand("docker", "logs", "ddev-router")
		t.Logf("\n=========== output of `docker logs ddev-router` ==========\n%s\n============\n", out)
		out, _ = exec.RunHostCommand("docker", "inspect", "ddev-router", "--format", "{{json .NetworkSettings.Networks}}")
		t.Logf("\n=========== output of `docker inspect ddev-router --format '{{json .NetworkSettings.Networks}}'` ==========\n%s\n============\n", out)

		for projName, projDir := range projects {
			app, err := ddevapp.GetActiveApp(projName)
			if err == nil {
				_ = app.Stop(true, false)
			}
			_ = os.RemoveAll(projDir)
		}
	})

	var apps []*ddevapp.DdevApp

	t.Run("setup_projects", func(t *testing.T) {
		// Create and configure both projects
		for projName, projDir := range projects {
			// Clean up any existing name conflicts
			app, err := ddevapp.GetActiveApp(projName)
			if err == nil {
				err = app.Stop(true, false)
				require.NoError(t, err)
			}

			// Create new app
			app, err = ddevapp.NewApp(projDir, false)
			require.NoError(t, err)
			app.Type = nodeps.AppTypePHP
			app.Name = projName

			if strings.Contains(projName, "app1") {
				app.AdditionalHostnames = []string{"api", "admin"}
				app.AdditionalFQDNs = []string{"test1.example.com"}
				app.RouterHTTPPort = app1HTTPPort
				app.RouterHTTPSPort = app1HTTPSPort
			} else {
				app.AdditionalHostnames = []string{"backend", "service"}
				app.AdditionalFQDNs = []string{"test2.example.com"}
				app.RouterHTTPPort = app2HTTPPort
				app.RouterHTTPSPort = app2HTTPSPort
			}

			err = app.WriteConfig()
			require.NoError(t, err)

			// Copy test index.php file
			err = fileutil.CopyFile(filepath.Join(origDir, "testdata", "TestNetworkAliases", "index.php"), filepath.Join(projDir, "index.php"))
			require.NoError(t, err)

			err = app.Start()
			require.NoError(t, err)

			apps = append(apps, app)
		}
	})

	// Get app references after setup
	var app1, app2 *ddevapp.DdevApp
	for _, app := range apps {
		if strings.Contains(app.Name, "app1") {
			app1 = app
		} else {
			app2 = app
		}
	}
	if app1 == nil || app2 == nil {
		t.Skip("setup_projects failed, skipping remaining subtests")
	}

	// Define test case structure
	type testCase struct {
		category    string
		name        string
		fromApp     *ddevapp.DdevApp
		toApp       *ddevapp.DdevApp
		httpURL     string
		httpsURL    string
		description string
	}

	// Create test case generator function
	createTestCases := func() []testCase {
		return []testCase{
			// Project name tests
			{
				category:    "project_name",
				name:        "app1_to_app2",
				fromApp:     app1,
				toApp:       app2,
				httpURL:     app2.GetHTTPURL(),
				httpsURL:    app2.GetHTTPSURL(),
				description: "app1 should be able to reach app2 by project name",
			},
			{
				category:    "project_name",
				name:        "app2_to_app1",
				fromApp:     app2,
				toApp:       app1,
				httpURL:     app1.GetHTTPURL(),
				httpsURL:    app1.GetHTTPSURL(),
				description: "app2 should be able to reach app1 by project name",
			},
			// Additional hostnames tests
			{
				category:    "additional_hostnames",
				name:        "app1_to_app2_backend",
				fromApp:     app1,
				toApp:       app2,
				httpURL:     strings.Replace(app2.GetHTTPURL(), app2.GetHostname(), "backend.ddev.site", 1),
				httpsURL:    strings.Replace(app2.GetHTTPSURL(), app2.GetHostname(), "backend.ddev.site", 1),
				description: "app1 should be able to reach app2 backend hostname",
			},
			{
				category:    "additional_hostnames",
				name:        "app1_to_app2_service",
				fromApp:     app1,
				toApp:       app2,
				httpURL:     strings.Replace(app2.GetHTTPURL(), app2.GetHostname(), "service.ddev.site", 1),
				httpsURL:    strings.Replace(app2.GetHTTPSURL(), app2.GetHostname(), "service.ddev.site", 1),
				description: "app1 should be able to reach app2 service hostname",
			},
			{
				category:    "additional_hostnames",
				name:        "app2_to_app1_api",
				fromApp:     app2,
				toApp:       app1,
				httpURL:     strings.Replace(app1.GetHTTPURL(), app1.GetHostname(), "api.ddev.site", 1),
				httpsURL:    strings.Replace(app1.GetHTTPSURL(), app1.GetHostname(), "api.ddev.site", 1),
				description: "app2 should be able to reach app1 api hostname",
			},
			{
				category:    "additional_hostnames",
				name:        "app2_to_app1_admin",
				fromApp:     app2,
				toApp:       app1,
				httpURL:     strings.Replace(app1.GetHTTPURL(), app1.GetHostname(), "admin.ddev.site", 1),
				httpsURL:    strings.Replace(app1.GetHTTPSURL(), app1.GetHostname(), "admin.ddev.site", 1),
				description: "app2 should be able to reach app1 admin hostname",
			},
			// Additional FQDNs tests
			{
				category:    "additional_fqdns",
				name:        "app1_to_app2",
				fromApp:     app1,
				toApp:       app2,
				httpURL:     strings.Replace(app2.GetHTTPURL(), app2.GetHostname(), "test2.example.com", 1),
				httpsURL:    strings.Replace(app2.GetHTTPSURL(), app2.GetHostname(), "test2.example.com", 1),
				description: "app1 should be able to reach app2 additional FQDNs",
			},
			{
				category:    "additional_fqdns",
				name:        "app2_to_app1",
				fromApp:     app2,
				toApp:       app1,
				httpURL:     strings.Replace(app1.GetHTTPURL(), app1.GetHostname(), "test1.example.com", 1),
				httpsURL:    strings.Replace(app1.GetHTTPSURL(), app1.GetHostname(), "test1.example.com", 1),
				description: "app2 should be able to reach app1 additional FQDNs",
			},
		}
	}

	// Group tests by category and run them
	allTestCases := createTestCases()
	categories := []string{"project_name", "additional_hostnames", "additional_fqdns"}
	for _, category := range categories {
		t.Run(category, func(t *testing.T) {
			for _, tc := range allTestCases {
				if tc.category != category {
					continue
				}
				// Test both HTTP and HTTPS URLs
				urls := map[string]string{
					"http":  tc.httpURL,
					"https": tc.httpsURL,
				}

				for protocol, url := range urls {
					t.Run(tc.name+"_"+protocol, func(t *testing.T) {
						curlCmd := "curl -sS --fail " + url
						out, _, err := tc.fromApp.Exec(&ddevapp.ExecOpts{
							Service: "web",
							Cmd:     curlCmd,
						})
						require.NoError(t, err)
						require.Contains(t, out, "Hello from "+tc.toApp.Name, "Response should contain %s project name (from %s, '%s')", tc.toApp.Name, tc.fromApp.Name, curlCmd)
					})
				}
			}
		})
	}
}
