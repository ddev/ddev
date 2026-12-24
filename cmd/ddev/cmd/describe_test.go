package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/output"
	"github.com/ddev/ddev/pkg/testcommon"
	"github.com/ddev/ddev/pkg/util"
	asrt "github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDescribeBadArgs ensures the binary behaves as expected when used with invalid arguments or working directories.
func TestDescribeBadArgs(t *testing.T) {
	assert := asrt.New(t)

	// Create a temporary directory and switch to it for the duration of this test.
	tmpdir := testcommon.CreateTmpDir("badargs")
	defer testcommon.CleanupDir(tmpdir)
	defer testcommon.Chdir(tmpdir)()

	// Ensure it fails if we run the vanilla describe outside of an application root.
	args := []string{"describe"}
	out, err := exec.RunCommand(DdevBin, args)
	assert.Error(err)
	assert.Contains(string(out), "Please specify a project name or change directories")

	// Ensure we get a failure if we run a describe on a named application which does not exist.
	args = []string{"describe", util.RandString(16)}
	out, err = exec.RunCommand(DdevBin, args)
	assert.Error(err)
	assert.Contains(string(out), "could not find requested project")

	// Ensure we get a failure if using too many arguments.
	args = []string{"describe", util.RandString(16), util.RandString(16)}
	out, err = exec.RunCommand(DdevBin, args)
	assert.Error(err)
	assert.Contains(string(out), "Too many arguments provided")
}

// TestCmdDescribe tests that the describe command works properly when using the binary.
func TestCmdDescribe(t *testing.T) {
	if dockerutil.IsAppleContainer() {
		t.Skip("Skipping: socktainer drops exposed-but-unpublished ports from Config.ExposedPorts")
	}
	testcommon.UsesAllTestSites(t)
	origDir, _ := os.Getwd()

	t.Setenv("DDEV_DEBUG", "")
	tmpDir := testcommon.CreateTmpDir("")

	t.Cleanup(func() {
		_ = os.Chdir(origDir)
		_ = os.RemoveAll(tmpDir)
	})
	out, err := exec.RunHostCommand(DdevBin, "config", "global", "--simple-formatting=false", "--table-style=default")
	require.NoError(t, err, "ddev config global failed with output: '%s'", out)
	t.Logf("ddev config global output: '%s'", out)
	globalconfig.EnsureGlobalConfig()

	require.NoError(t, err, "ddev config global failed with output: '%s'", out)

	// Test both stopped and running states
	for _, state := range []struct {
		name    string
		running bool
	}{
		{"stopped", false},
		{"running", true},
	} {
		for _, v := range TestSites {
			t.Run(v.Name+"_"+state.name, func(t *testing.T) {
				app, err := ddevapp.NewApp(v.Dir, false)
				require.NoError(t, err)
				overrideFile := app.GetConfigPath("docker-compose.override.yaml")
				err = fileutil.CopyFile(filepath.Join(origDir, "testdata", "TestCmdDescribe", "docker-compose.override.yaml"), overrideFile)
				require.NoError(t, err)

				t.Cleanup(func() {
					err = os.Remove(overrideFile)
					require.NoError(t, err)
					err = app.Start()
					require.NoError(t, err)
				})

				// Start or stop based on test state
				if state.running {
					err = app.Start()
					require.NoError(t, err)
				} else {
					err = app.Stop(false, false)
					require.NoError(t, err)
					// Ensure we have fresh compose config for stopped state
					_ = app.DockerEnv()
					err = app.WriteDockerComposeYAML()
					require.NoError(t, err)
					err = app.UpdateGlobalProjectList()
					require.NoError(t, err)
				}

				// First, try to do a describe from another directory.
				err = os.Chdir(tmpDir)
				require.NoError(t, err)

				out, err = exec.RunHostCommand(DdevBin, "describe", v.Name)
				require.NoError(t, err, "output=%s", out)
				require.Contains(t, string(out), "SERVICE")
				require.Contains(t, string(out), "STAT")
				require.Contains(t, string(out), v.Name)
				if state.running {
					require.Contains(t, string(out), "OK")
				} else {
					require.Contains(t, string(out), "stopped")
				}
				// web ports
				require.Contains(t, string(out), "web:5492")
				require.Contains(t, string(out), "web:12394")
				require.NotContains(t, string(out), "web:5492 ->")
				require.NotContains(t, string(out), "web:12394 ->")
				if state.running {
					require.Contains(t, string(out), "  - web:5222 -> 127.0.0.1:5332")
					require.Regexp(t, regexp.MustCompile(" {2}- web:12445 -> 127.0.0.1:[0-9]+"), string(out))
				} else {
					require.NotContains(t, string(out), "web:5222 ->")
					require.NotContains(t, string(out), "web:12445 ->")
					require.Contains(t, string(out), "web:5222")
					require.Contains(t, string(out), "web:12445")
				}
				// db ports
				require.Contains(t, string(out), "db:4352")
				require.NotContains(t, string(out), "db:4352 ->")
				if state.running {
					require.Contains(t, string(out), "db:3999 -> 127.0.0.1:12312")
					require.Regexp(t, regexp.MustCompile(" {2}- db:54355 -> 127.0.0.1:[0-9]+"), string(out))
				} else {
					require.NotContains(t, string(out), "db:3999 ->")
					require.NotContains(t, string(out), "db:54355 ->")
					require.Contains(t, string(out), "db:3999")
					require.Contains(t, string(out), "db:54355")
				}
				// busybox1 for no exposed ports
				require.Contains(t, string(out), "InDocker: busybox1")
				// busybox2 for ONLY exposed ports (no host ports)
				require.Contains(t, string(out), "InDocker:")
				require.NotContains(t, string(out), "InDocker: busybox2")
				require.Contains(t, string(out), "  - busybox2:3333")
				require.NotContains(t, string(out), "  - busybox2:3333 ->")
				// busybox2 x-ddev.describe-url-ports
				require.Contains(t, string(out), "url-port Test service description for busybox2")
				require.Contains(t, string(out), "User: busybox2")
				require.Contains(t, string(out), "Password: secret")

				// Now try from within the project directory
				err = os.Chdir(v.Dir)
				require.NoError(t, err)
				out, err = exec.RunHostCommand(DdevBin, "describe")
				require.NoError(t, err, "output=%s", out)
				require.Contains(t, string(out), "SERVICE")
				require.Contains(t, string(out), "STAT")
				require.Contains(t, string(out), v.Name)
				if state.running {
					require.Contains(t, string(out), "OK")
				} else {
					require.Contains(t, string(out), "stopped")
				}
				// web ports
				require.Contains(t, string(out), "web:5492")
				require.Contains(t, string(out), "web:12394")
				require.NotContains(t, string(out), "web:5492 ->")
				require.NotContains(t, string(out), "web:12394 ->")
				if state.running {
					require.Contains(t, string(out), "  - web:5222 -> 127.0.0.1:5332")
					require.Regexp(t, regexp.MustCompile(" {2}- web:12445 -> 127.0.0.1:[0-9]+"), string(out))
				} else {
					require.NotContains(t, string(out), "web:5222 ->")
					require.NotContains(t, string(out), "web:12445 ->")
					require.Contains(t, string(out), "web:5222")
					require.Contains(t, string(out), "web:12445")
				}
				// db ports
				require.Contains(t, string(out), "db:4352")
				require.NotContains(t, string(out), "db:4352 ->")
				if state.running {
					require.Contains(t, string(out), "db:3999 -> 127.0.0.1:12312")
					require.Regexp(t, regexp.MustCompile(" {2}- db:54355 -> 127.0.0.1:[0-9]+"), string(out))
				} else {
					require.NotContains(t, string(out), "db:3999 ->")
					require.NotContains(t, string(out), "db:54355 ->")
					require.Contains(t, string(out), "db:3999")
					require.Contains(t, string(out), "db:54355")
				}
				// busybox1 for no exposed ports
				require.Contains(t, string(out), "InDocker: busybox1")
				// busybox2 for ONLY exposed ports (no host ports)
				require.Contains(t, string(out), "InDocker:")
				require.NotContains(t, string(out), "InDocker: busybox2")
				require.Contains(t, string(out), "  - busybox2:3333")
				require.NotContains(t, string(out), "  - busybox2:3333 ->")
				// busybox2 x-ddev.describe
				require.Contains(t, string(out), "Test service description for busybox2")

				// Test describe in current directory with json flag
				out, err = exec.RunHostCommand(DdevBin, "describe", "-j")
				require.NoError(t, err, "output=%s", out)
				logItems, err := unmarshalJSONLogs(out)
				require.NoError(t, err, "Unable to unmarshal ===\n%s\n===\n", out)

				// The description log should be next last item; there may be a warning
				// or other info before that.
				var raw map[string]any
				rawFound := false
				var item map[string]any
				for _, item = range logItems {
					if item["level"] == "info" {
						if raw, rawFound = item["raw"].(map[string]any); rawFound {
							break
						}
					}
				}
				require.True(t, rawFound, "did not find 'raw' in item in logItems\n===\n%s\n===\n", out)
				if state.running {
					require.EqualValues(t, "running", raw["status"])
					require.EqualValues(t, "running", raw["status_desc"])
				} else {
					require.EqualValues(t, "stopped", raw["status"])
					require.EqualValues(t, "stopped", raw["status_desc"])
				}
				require.EqualValues(t, v.Name, raw["name"])
				require.Equal(t, fileutil.ShortHomeJoin(v.Dir), raw["shortroot"].(string))
				require.EqualValues(t, v.Dir, raw["approot"].(string))

				// exposed and host ports
				require.Contains(t, raw, "services")
				services := raw["services"].(map[string]any)
				// web ports
				require.Contains(t, services, "web")
				web := services["web"].(map[string]any)

				require.Contains(t, web["exposed_ports"], "5492,")
				require.Contains(t, web["exposed_ports"], ",57497")

				var webExposedPortsInt []int
				for p := range strings.SplitSeq(web["exposed_ports"].(string), ",") {
					i, err := strconv.Atoi(p)
					asrt.NoError(t, err)
					webExposedPortsInt = append(webExposedPortsInt, i)
				}
				require.True(t, slices.IsSorted(webExposedPortsInt))

				if state.running {
					require.Contains(t, web["host_ports"], "5332,")
					require.Contains(t, web["host_ports"], ",5555,")

					var webHostPortsInt []int
					for p := range strings.SplitSeq(web["host_ports"].(string), ",") {
						i, err := strconv.Atoi(p)
						asrt.NoError(t, err)
						webHostPortsInt = append(webHostPortsInt, i)
					}
					require.True(t, slices.IsSorted(webHostPortsInt))
				} else {
					require.Equal(t, web["host_ports"], "")
				}

				require.Contains(t, web, "host_ports_mapping")
				webPortMapping := web["host_ports_mapping"].([]any)
				var webPortMappingTest = map[string]string{}
				var webPortMappingReverseTest = map[string]string{}
				var webPortMappingExposedPortInt []int
				for _, portMapping := range webPortMapping {
					i, err := strconv.Atoi(portMapping.(map[string]any)["exposed_port"].(string))
					asrt.NoError(t, err)
					webPortMappingExposedPortInt = append(webPortMappingExposedPortInt, i)
					webPortMappingTest[portMapping.(map[string]any)["host_port"].(string)] = portMapping.(map[string]any)["exposed_port"].(string)
					webPortMappingReverseTest[portMapping.(map[string]any)["exposed_port"].(string)] = portMapping.(map[string]any)["host_port"].(string)
				}
				require.True(t, slices.IsSorted(webPortMappingExposedPortInt))
				if state.running {
					require.Contains(t, webPortMappingTest, "5332")
					require.Equal(t, "5222", webPortMappingTest["5332"])
					require.Contains(t, webPortMappingReverseTest, "12445")
					require.Regexp(t, regexp.MustCompile("[0-9]+"), webPortMappingReverseTest["12445"])
				} else {
					require.Len(t, webPortMappingTest, 0)
					require.Len(t, webPortMappingReverseTest, 0)
				}

				// db ports
				require.Contains(t, services, "db")
				db := services["db"].(map[string]any)

				require.Contains(t, db["exposed_ports"], "4352,")
				require.Contains(t, db["exposed_ports"], ",6594")

				var dbExposedPortsInt []int
				for p := range strings.SplitSeq(db["exposed_ports"].(string), ",") {
					i, err := strconv.Atoi(p)
					asrt.NoError(t, err)
					dbExposedPortsInt = append(dbExposedPortsInt, i)
				}
				require.True(t, slices.IsSorted(dbExposedPortsInt))

				if state.running {
					require.Contains(t, db["host_ports"], "12312,")

					var dbbHostPortsInt []int
					for p := range strings.SplitSeq(web["host_ports"].(string), ",") {
						i, err := strconv.Atoi(p)
						asrt.NoError(t, err)
						dbbHostPortsInt = append(dbbHostPortsInt, i)
					}
					require.True(t, slices.IsSorted(dbbHostPortsInt))
				} else {
					require.Equal(t, db["host_ports"], "")
				}

				dbPortMapping := db["host_ports_mapping"].([]any)
				var dbPortMappingTest = map[string]string{}
				var dbPortMappingReverseTest = map[string]string{}
				var dbPortMappingExposedPortInt []int
				for _, portMapping := range dbPortMapping {
					i, err := strconv.Atoi(portMapping.(map[string]any)["exposed_port"].(string))
					asrt.NoError(t, err)
					dbPortMappingExposedPortInt = append(dbPortMappingExposedPortInt, i)
					dbPortMappingTest[portMapping.(map[string]any)["host_port"].(string)] = portMapping.(map[string]any)["exposed_port"].(string)
					dbPortMappingReverseTest[portMapping.(map[string]any)["exposed_port"].(string)] = portMapping.(map[string]any)["host_port"].(string)
				}
				require.True(t, slices.IsSorted(dbPortMappingExposedPortInt))
				if state.running {
					require.Contains(t, dbPortMappingTest, "12312")
					require.Equal(t, "3999", dbPortMappingTest["12312"])
					require.Contains(t, dbPortMappingReverseTest, "54355")
					require.Regexp(t, regexp.MustCompile("[0-9]+"), dbPortMappingReverseTest["54355"])
				} else {
					require.Len(t, dbPortMappingTest, 0)
					require.Len(t, dbPortMappingReverseTest, 0)
				}
				// busybox1 for no exposed ports
				require.Contains(t, services, "busybox1")
				busybox1 := services["busybox1"].(map[string]any)
				require.Equal(t, "", busybox1["exposed_ports"].(string))
				require.Equal(t, "", busybox1["host_ports"].(string))
				require.Equal(t, make([]any, 0), busybox1["host_ports_mapping"])
				require.Contains(t, busybox1, "host_ports_mapping")
				// busybox2 for ONLY exposed ports (no host ports)
				require.Contains(t, services, "busybox2")
				busybox2 := services["busybox2"].(map[string]any)
				require.Equal(t, "3333", busybox2["exposed_ports"].(string))
				require.Equal(t, "", busybox2["host_ports"].(string))
				require.Equal(t, make([]any, 0), busybox2["host_ports_mapping"])
				require.Contains(t, busybox2, "host_ports_mapping")
				// busybox2 x-ddev.describe in JSON output
				require.Contains(t, busybox2, "describe-url-port")
				require.Equal(t, "url-port Test service description for busybox2", busybox2["describe-url-port"].(string))
				require.Contains(t, busybox2, "describe-info")
				require.Equal(t, "User: busybox2\nPassword: secret", busybox2["describe-info"].(string))

				require.NotEmpty(t, item["msg"])

				// Project must be stopped or later projects will collide on
				// the docker-compose.override ports
				err = app.Stop(false, false)
				require.NoError(t, err)
			})
		}
	}
}

// TestCmdDescribeAppFunction performs unit tests on the describeApp function from the working directory.
func TestCmdDescribeAppFunction(t *testing.T) {
	testcommon.SkipIfRepeated(t)
	testcommon.UsesAllTestSites(t)
	origDir, _ := os.Getwd()
	for i, v := range TestSites {
		err := os.Chdir(v.Dir)
		require.NoError(t, err)

		app, err := ddevapp.GetActiveApp("")
		require.NoError(t, err)

		err = app.Start()
		require.NoError(t, err)

		t.Cleanup(func() {
			_ = os.Chdir(origDir)
			_ = app.Restart()
		})

		desc, err := app.Describe(false)
		require.NoError(t, err)
		require.EqualValues(t, ddevapp.SiteRunning, desc["status"])
		require.EqualValues(t, ddevapp.SiteRunning, desc["status_desc"])
		require.EqualValues(t, app.GetName(), desc["name"])
		require.EqualValues(t, fileutil.ShortHomeJoin(v.Dir), desc["shortroot"].(string))
		require.EqualValues(t, v.Dir, desc["approot"].(string))
		require.Equal(t, app.GetHTTPURL(), desc["httpurl"])
		require.Equal(t, app.GetName(), desc["name"])
		require.Equal(t, "healthy", desc["router_status"], "project #%d %s desc does not have healthy router status", i, app.Name)
		require.Contains(t, desc, "ssh_agent_status_log")
		require.Equal(t, v.Dir, desc["approot"])

		// Stop the router using Docker and then check the describe
		_, err = exec.RunCommand("docker", []string{"stop", "ddev-router"})
		require.NoError(t, err)
		desc, err = app.Describe(false)
		require.NoError(t, err)
		require.Equal(t, "exited", desc["router_status"])
	}
}

// TestCmdDescribeAppUsingSitename performs unit tests on the describeApp function using the sitename as an argument.
func TestCmdDescribeAppUsingSitename(t *testing.T) {
	testcommon.UsesAllTestSites(t)
	assert := asrt.New(t)

	// Create a temporary directory and switch to it for the duration of this test.
	tmpdir := testcommon.CreateTmpDir("describeAppUsingSitename")
	defer testcommon.CleanupDir(tmpdir)
	defer testcommon.Chdir(tmpdir)()

	for _, v := range TestSites {
		app, err := ddevapp.NewApp(v.Dir, false)
		require.NoError(t, err)
		if status, _ := app.SiteStatus(); status != ddevapp.SiteRunning {
			err = app.Start()
			require.NoError(t, err)
		}
		app, err = ddevapp.GetActiveApp(v.Name)
		assert.NoError(err)
		desc, err := app.Describe(false)
		assert.NoError(err)
		assert.EqualValues(ddevapp.SiteRunning, desc["status"])
		assert.EqualValues(ddevapp.SiteRunning, desc["status_desc"])
		assert.EqualValues(app.GetName(), desc["name"])
		assert.EqualValues(fileutil.ShortHomeJoin(v.Dir), desc["shortroot"].(string))
		assert.EqualValues(v.Dir, desc["approot"].(string))

		out, _ := json.Marshal(desc)
		assert.NoError(err)
		assert.Contains(string(out), "running")
		assert.Contains(string(out), fileutil.ShortHomeJoin(v.Dir))
	}
}

// TestCmdDescribeAppWithInvalidParams performs unit tests on the describeApp function using a variety of invalid parameters.
func TestCmdDescribeAppWithInvalidParams(t *testing.T) {
	assert := asrt.New(t)

	// Create a temporary directory and switch to it for the duration of this test.
	tmpdir := testcommon.CreateTmpDir("TestCmdDescribeAppWithInvalidParams")
	defer testcommon.CleanupDir(tmpdir)
	defer testcommon.Chdir(tmpdir)()

	// Ensure describeApp fails from an invalid working directory.
	_, err := ddevapp.GetActiveApp("")
	assert.Error(err)

	// Ensure describeApp fails with invalid site-names.
	_, err = ddevapp.GetActiveApp(util.RandString(16))
	assert.Error(err)

	// Change to a site's working directory and ensure a failure still occurs with a invalid site name.
	cleanup := TestSites[0].Chdir()
	_, err = ddevapp.GetActiveApp(util.RandString(16))
	assert.Error(err)
	cleanup()
}

// unmarshalJSONLogs takes a string buffer and splits it into lines,
// discards empty lines, and unmarshals into an array of logs
func unmarshalJSONLogs(in string) ([]output.Fields, error) {
	logData := make([]output.Fields, 0)
	logStrings := strings.SplitSeq(in, "\n")

	for logLine := range logStrings {
		if logLine != "" {
			data := make(output.Fields, 4)
			err := json.Unmarshal([]byte(logLine), &data)
			if err != nil {
				return []output.Fields{}, fmt.Errorf("failed to unmarshal logLine='%v'", logLine)
			}
			logData = append(logData, data)
		}
	}
	return logData, nil
}
