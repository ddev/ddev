package cmd

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/testcommon"
	"github.com/ddev/ddev/pkg/util"
	"github.com/ddev/ddev/pkg/versionconstants"
	"github.com/docker/compose/v5/pkg/api"
	asrt "github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCmdExecBadArgs run `ddev exec` without the proper args
func TestCmdExecBadArgs(t *testing.T) {
	// Change to the first DevTestSite for the duration of this test.
	defer TestSites[0].Chdir()()
	assert := asrt.New(t)

	args := []string{"exec"}
	out, err := exec.RunCommand(DdevBin, args)
	assert.Error(err)
	assert.Contains(string(out), "Usage:")
}

// TestCmdExecTerminalChild runs execs in the child process that ddev uses
// when stdin is a terminal. A test has no terminal, so it starts the child
// through dockerutil.ExecInChild.
func TestCmdExecTerminalChild(t *testing.T) {
	app, err := ddevapp.NewApp(TestSites[0].Dir, false)
	require.NoError(t, err)
	// 200 KB, more than Linux allows in one environment variable.
	bigArgs := slices.Repeat([]string{strings.Repeat("a", 2000)}, 100)
	// Engines word this error differently; Podman's says only "received 500".
	// The test binary can't start a child, so ExecWithStreams runs in-process.
	badUserOpts := api.RunOptions{Service: "web", User: "nosuchuser", Command: []string{"true"}}
	inProcessErr := dockerutil.ExecWithStreams(app.GetComposeProjectName(), badUserOpts, io.Discard, io.Discard)
	require.Error(t, inProcessErr)

	tests := []struct {
		name    string
		opts    api.RunOptions
		wantOut string
		wantErr string
	}{
		{"exit status", api.RunOptions{Service: "web", Command: []string{"sh", "-c", "echo out; exit 3"}}, "out\n", "exit status 3"},
		{"daemon error", badUserOpts, "", inProcessErr.Error()},
		{"large options", api.RunOptions{Service: "web", Command: append([]string{"sh", "-c", "echo $#", "x"}, bigArgs...)}, "100\n", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			err := dockerutil.ExecInChild(DdevBin, app.GetComposeProjectName(), tc.opts, nil, &out, &out)
			if tc.wantErr == "" {
				require.NoError(t, err, "output=%s", out.String())
			} else {
				require.ErrorContains(t, err, tc.wantErr, "output=%s", out.String())
			}
			// Kiri also writes a failed exec start to the exec's stderr.
			if tc.wantErr != "" && dockerutil.IsKiri() {
				return
			}
			require.Equal(t, tc.wantOut, out.String())
		})
	}
}

// TestCmdExec runs a number of exec commands to verify behavior
func TestCmdExec(t *testing.T) {
	assert := asrt.New(t)
	origDir, err := os.Getwd()
	require.NoError(t, err)
	t.Setenv("DDEV_DEBUG", "")

	site := TestSites[0]

	// Configure and start a different project
	projectFlagAppName := "TestCmdProjectFlag" + t.Name()
	// If it already existed we need to delete it first from the global list.
	_ = globalconfig.RemoveProjectInfo(projectFlagAppName)
	testDir := testcommon.CreateTmpDir(projectFlagAppName)
	projectFlagApp, err := ddevapp.NewApp(testDir, false)
	require.NoError(t, err)
	err = projectFlagApp.WriteConfig()
	require.NoError(t, err)
	_, err = os.Create(filepath.Join(testDir, "my-new-project-file.txt"))
	require.NoError(t, err)
	err = os.Chdir(testDir)
	require.NoError(t, err)
	out, err := exec.RunHostCommand(DdevBin, "start", "-y")
	require.NoError(t, err, "failed to start, out=%v, err=%v", out, err)

	// Set current directory to the initial one.
	err = os.Chdir(site.Dir)
	require.NoError(t, err)

	t.Cleanup(func() {
		err = projectFlagApp.Stop(true, false)
		require.NoError(t, err)
		err = os.Chdir(origDir)
		assert.NoError(err)
		_ = os.RemoveAll(testDir)
	})
	app, err := ddevapp.GetActiveApp(site.Name)
	assert.NoError(err)

	// Test default invocation
	out, err = exec.RunHostCommand(DdevBin, "exec", "pwd")
	assert.NoError(err)
	assert.Contains(out, "/var/www/html")

	// Test specifying project and service: instead of the project in the
	// current folder, run this on our newly created project.
	out, err = exec.RunHostCommand(DdevBin, "-p", projectFlagApp.Name, "-s", "web", "exec", "ls")
	assert.NoError(err)
	assert.Contains(out, "my-new-project-file.txt")

	// Test specifying service
	out, err = exec.RunHostCommand(DdevBin, "-s", "db", "exec", "pwd")
	assert.NoError(err)
	assert.Contains(out, "/")

	// Test specifying working directory
	out, err = exec.RunHostCommand(DdevBin, "exec", "-d", "/bin", "pwd")
	assert.NoError(err)
	assert.Contains(out, "/bin")

	// Test specifying service and working directory
	out, err = exec.RunHostCommand(DdevBin, "exec", "-s", "db", "-d", "/var", "pwd")
	assert.NoError(err)
	assert.Contains(out, "/var")

	// Test with raw cmd
	out, err = exec.RunHostCommand(DdevBin, "exec", "--raw", "--", "ls", "/usr/local")
	assert.NoError(err)
	assert.True(strings.HasPrefix(out, "bin\netc\ngames\ninclude"), `expected '%v' to start with '%s'`, out, `bin\netc\ngames\ninclude`)

	// Test with raw cmd and bash
	out, err = exec.RunHostCommand(DdevBin, "exec", "--raw", "bash", "-c", "ls /usr/local")
	assert.NoError(err)
	assert.True(strings.HasPrefix(out, "bin\netc\ngames\ninclude"), `expected '%v' to start with '%s'`, out, `bin\netc\games\include`)

	// Test sudo
	out, err = exec.RunHostCommand(DdevBin, "exec", "sudo", "whoami")
	assert.NoError(err)
	assert.Contains(out, "root")

	out, err = exec.RunHostCommand(DdevBin, "exec", "-u", "root", "whoami")
	assert.NoError(err)
	assert.Contains(out, "root")

	out, err = exec.RunHostCommand(DdevBin, "exec", "-u", "root", "-s", "db", "whoami")
	assert.NoError(err)
	assert.Contains(out, "root")

	out, err = exec.RunHostCommand(DdevBin, "exec", "-u", "0", "-s", "db", "whoami")
	assert.NoError(err)
	assert.Contains(out, "root")

	out, err = exec.RunHostCommand(DdevBin, "exec", "--raw", "-u", "root", "--", "whoami")
	assert.NoError(err)
	assert.Contains(out, "root")

	// Test that an nonexistent working directory generates an error.
	// runc (Docker) emits "no such file or directory" while crun (Podman)
	// emits "No such file or directory", so compare case-insensitively.
	// socktainer creates a missing exec working directory (socktainer#499).
	if !dockerutil.IsAppleContainer() {
		out, err = exec.RunHostCommand(DdevBin, "exec", "-d", "/does/not/exist", "pwd")
		assert.Error(err)
		assert.Contains(strings.ToLower(out), "no such file or directory")
	}

	_, err = exec.RunHostCommand(DdevBin, "exec", "ls >/var/www/html/TestCmdExec-${OSTYPE}.txt")
	assert.NoError(err)
	err = app.MutagenSyncFlush()
	assert.NoError(err)
	assert.FileExists(filepath.Join(site.Dir, "TestCmdExec-linux-gnu.txt"))

	_, err = exec.RunHostCommand(DdevBin, "exec", "ls >/dev/null && touch /var/www/html/TestCmdExec-touch-all-in-one.txt")
	assert.NoError(err)

	// We have created it in the container, must flush before looking for it on host again
	err = app.MutagenSyncFlush()
	assert.NoError(err)

	assert.FileExists(filepath.Join(site.Dir, "TestCmdExec-touch-all-in-one.txt"))

	// Checking how '&&' works in Bash
	bash := util.FindBashPath()
	out, err = exec.RunHostCommand(bash, "-c", fmt.Sprintf("%s exec 'true && pwd'", DdevBin))
	assert.NoError(err)
	assert.Equal("/var/www/html", strings.TrimSpace(out))

	out, err = exec.RunHostCommand(bash, "-c", fmt.Sprintf("%s exec true && pwd", DdevBin))
	assert.NoError(err)
	assert.NotEqual("/var/www/html", strings.TrimSpace(out))

	// Create a bash script for testing
	_, err = exec.RunHostCommand(DdevBin, "exec", "echo 'for i; do echo $i; done' > echo_args.sh")
	assert.NoError(err)
	err = app.MutagenSyncFlush()
	assert.NoError(err)
	assert.FileExists(filepath.Join(site.Dir, "echo_args.sh"))

	// Arguments with spaces should not be split, quotes should be preserved
	out, err = exec.RunHostCommand(DdevBin, "exec", "bash", "echo_args.sh", "string with \"quotes\" and spaces", "another 'quoted' string")
	assert.NoError(err)
	assert.Equal("string with \"quotes\" and spaces\nanother 'quoted' string", strings.TrimSpace(out))

	// Bash expansion should work
	out, err = exec.RunHostCommand(DdevBin, "exec", "echo", "$IS_DDEV_PROJECT")
	assert.NoError(err)
	assert.Equal("true", strings.TrimSpace(out))

	// Bash expansion should work (using arg with spaces)
	out, err = exec.RunHostCommand(DdevBin, "exec", "echo", "$IS_DDEV_PROJECT\n${DDEV_NON_EXISTING_TEST_VARIABLE:-foobar}")
	assert.NoError(err)
	assert.Equal("true\nfoobar", strings.TrimSpace(out))

	// Bash expansion doesn't work with --raw, it's expected
	out, err = exec.RunHostCommand(DdevBin, "exec", "--raw", "echo", "$IS_DDEV_PROJECT")
	assert.NoError(err)
	// Expect a literal string here instead of a variable
	// because this is not being run in Bash, i.e., not `docker-compose exec bash -c "command"`,
	// but `docker-compose exec "command"`
	assert.Equal("$IS_DDEV_PROJECT", strings.TrimSpace(out))

	// Bash expansion doesn't work with --raw, it's expected (using arg with spaces)
	out, err = exec.RunHostCommand(DdevBin, "exec", "--raw", "echo", "$IS_DDEV_PROJECT\n${DDEV_NON_EXISTING_TEST_VARIABLE:-foobar}")
	assert.NoError(err)
	// Expect a literal string here instead of a variable
	// because this is not being run in Bash, i.e., not `docker-compose exec bash -c "command"`,
	// but `docker-compose exec "command"`
	assert.Equal("$IS_DDEV_PROJECT\n${DDEV_NON_EXISTING_TEST_VARIABLE:-foobar}", strings.TrimSpace(out))

	bashPath := util.FindBashPath()
	// Make sure we can pipe things into ddev exec and have them work in stdin inside container
	filename := t.Name() + "_junk.txt"
	_, err = exec.RunHostCommand(bashPath, "-c", fmt.Sprintf(`printf "This file was piped into ddev exec" | %s exec "cat >/var/www/html/%s"`, DdevBin, filename))
	assert.NoError(err)
	err = app.MutagenSyncFlush()
	assert.NoError(err)
	require.FileExists(t, filepath.Join(site.Dir, filename))

	content, err := os.ReadFile(filepath.Join(site.Dir, filename))
	assert.NoError(err)
	assert.Equal("This file was piped into ddev exec", string(content))

	// Piped stdin must reach a raw command too
	out, err = exec.RunHostCommand(bashPath, "-c", fmt.Sprintf(`printf "This was piped into ddev exec --raw" | %s exec --raw cat`, DdevBin))
	require.NoError(t, err, "output: %s", out)
	require.Equal(t, "This was piped into ddev exec --raw", out)

	// Hooks run once and must not consume piped stdin
	hooksFile := app.GetConfigPath("config.exec-stdin.yaml")
	t.Cleanup(func() { _ = os.Remove(hooksFile) })
	for _, task := range []string{"exec", "exec-host"} {
		err = os.WriteFile(hooksFile, []byte("hooks:\n  pre-exec:\n    - "+task+": echo hook && cat\n"), 0644)
		require.NoError(t, err)
		for _, flag := range []string{"", "--raw"} {
			out, err = exec.RunHostCommand(bashPath, "-c", fmt.Sprintf(`printf piped | %s exec %s cat`, DdevBin, flag))
			require.NoError(t, err, "task=%s flag=%s output: %s", task, flag, out)
			require.Equal(t, "hook\npiped", out, "task=%s flag=%s", task, flag)
		}
	}
	require.NoError(t, os.Remove(hooksFile))

	// Regression check for \r injection when stdin is a TTY but stdout is piped.
	// script(1) supplies the TTY stdin that `go test` doesn't.
	if !nodeps.IsLinux() {
		t.Log("Skipping TTY regression check: requires Linux")
	} else if !util.IsCommandAvailable("script") {
		t.Log("Skipping TTY regression check: script(1) not found in PATH")
	} else {
		t.Log("Running TTY regression check via script(1)")
		out, err := exec.RunHostCommand("script", "-qec", fmt.Sprintf("%s exec echo hello | cat -A", DdevBin), "/dev/null")
		assert.NoError(err)
		assert.NotContains(out, "^M", "ddev exec must not inject \\r when stdout is piped, even if stdin is a terminal")
	}

	// Make sure that redirection of output from ddev exec works
	f, err := os.CreateTemp("", "")
	err = f.Close()
	assert.NoError(err)
	defer os.Remove(f.Name()) // nolint: errcheck

	bashTempName := f.Name()
	if nodeps.IsWindows() {
		bashTempName = util.WindowsPathToCygwinPath(bashTempName)
	}
	_, err = exec.RunHostCommand(bashPath, "-c", fmt.Sprintf("%s exec ls -l //usr/local/bin/composer >%s", DdevBin, bashTempName))

	out, err = fileutil.ReadFileIntoString(f.Name())
	assert.NoError(err)
	assert.Contains(out, "/usr/local/bin/composer")
}

// TestCmdExecContainerUser verifies that `ddev exec -s <service>` defaults to
// the service's configured x-ddev.container-user, matching
// `ddev ssh -s <service>`, and that an explicit -u still overrides it.
// See https://github.com/ddev/ddev/issues/8806.
func TestCmdExecContainerUser(t *testing.T) {
	testcommon.SkipUnlessDefaultEnvironment(t)
	assert := asrt.New(t)
	origDir, err := os.Getwd()
	require.NoError(t, err)

	testDir := testcommon.CreateTmpDir(t.Name())
	err = os.Chdir(testDir)
	require.NoError(t, err)

	app, err := ddevapp.NewApp(testDir, true)
	require.NoError(t, err)
	app.Name = strings.ToLower(t.Name())
	err = app.WriteConfig()
	require.NoError(t, err)

	composeContent := fmt.Sprintf(`
services:
  container-user-svc:
    container_name: ddev-${DDEV_SITENAME}-container-user-svc
    image: %s:%s
    x-ddev:
      container-user: www-data
    init: true
    command: ["sleep", "infinity"]
    labels:
      com.ddev.approot: ${DDEV_APPROOT}
      com.ddev.site-name: ${DDEV_SITENAME}
    restart: "no"
    healthcheck:
      test: "true"
`, versionconstants.WebImg, versionconstants.WebTag)
	err = os.WriteFile(app.GetConfigPath("docker-compose.container-user-svc.yaml"), []byte(composeContent), 0644)
	require.NoError(t, err)

	err = app.Start()
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = app.Stop(true, false)
		_ = os.Chdir(origDir)
		_ = os.RemoveAll(testDir)
	})

	out, err := exec.RunHostCommand(DdevBin, "exec", "-s", "container-user-svc", "id", "-un")
	require.NoError(t, err, "output: %s", out)
	assert.Equal("www-data", strings.TrimSpace(out))

	out, err = exec.RunHostCommand(DdevBin, "exec", "-s", "container-user-svc", "-u", "root", "id", "-un")
	require.NoError(t, err, "output: %s", out)
	assert.Equal("root", strings.TrimSpace(out))
}
