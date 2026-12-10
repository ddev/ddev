package cmd

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/exec"
	asrt "github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCmdAutostart verifies that commands auto-start a stopped project
// instead of failing with "no running container" errors.
func TestCmdAutostart(t *testing.T) {
	assert := asrt.New(t)

	origDir, _ := os.Getwd()
	site := TestSites[0]
	err := os.Chdir(site.Dir)
	require.NoError(t, err)

	app, err := ddevapp.NewApp(site.Dir, false)
	require.NoError(t, err)

	t.Cleanup(func() {
		err = app.Start()
		assert.NoError(err)
		err = os.Chdir(origDir)
		assert.NoError(err)
	})

	// Stop the project so we can verify auto-start behavior
	err = app.Stop(false, false)
	require.NoError(t, err)

	// Debug output shows where a command stopped if it hangs.
	t.Setenv("DDEV_DEBUG", "true")

	// ddev exec should auto-start the project
	out, err := runAutostartCommand(nil, DdevBin, "exec", "pwd")
	assert.NoError(err, "ddev exec should auto-start stopped project, output=%s", out)
	assert.Contains(out, "/var/www/html")

	// Stop again to test ddev ssh
	err = app.Stop(false, false)
	require.NoError(t, err)

	// ddev ssh should auto-start the project; "exit" on stdin ends the shell.
	// Running ddev directly, without bash, lets a timeout kill ddev itself.
	out, err = runAutostartCommand(strings.NewReader("exit\n"), DdevBin, "ssh")
	assert.NoError(err, "ddev ssh should auto-start stopped project, output=%s", out)

	// Verify the app is running now (auto-start left it running)
	status, _ := app.SiteStatus()
	assert.Equal(ddevapp.SiteRunning, status, "app should be running after auto-start by ddev ssh")
}

// runAutostartCommand runs a command with the given stdin, which may be nil,
// streams its output to the test log as it happens, and stops it after 10
// minutes. `ddev ssh` here has hung on OrbStack, WSL2 Docker Desktop and
// rootless Docker, with nothing in the log to show where. On a timeout,
// SIGQUIT makes the Go runtime print every goroutine's stack before the kill.
func runAutostartCommand(stdin io.Reader, name string, args ...string) (string, error) {
	const timeout = 10 * time.Minute
	var captured bytes.Buffer
	c := exec.HostCommand(name, args...)
	c.Env = append(c.Env, "GOTRACEBACK=all")
	c.Stdin = stdin
	// One writer for both streams: os/exec then copies them in a single
	// goroutine, so writes to captured don't race.
	out := io.MultiWriter(os.Stdout, &captured)
	c.Stdout = out
	c.Stderr = out
	// WaitDelay stops Wait from blocking after the kill if another process
	// still holds the output pipes.
	c.WaitDelay = 10 * time.Second
	if err := c.Start(); err != nil {
		return "", err
	}
	var timedOut atomic.Bool
	timer := time.AfterFunc(timeout, func() {
		timedOut.Store(true)
		// Windows can't send SIGQUIT, so kill at once there.
		if c.Process.Signal(syscall.SIGQUIT) != nil {
			_ = c.Process.Kill()
			return
		}
		time.AfterFunc(10*time.Second, func() { _ = c.Process.Kill() })
	})
	err := c.Wait()
	timer.Stop()
	if timedOut.Load() {
		err = fmt.Errorf("%s %v stopped after %v, see the goroutine dump above: %v", name, args, timeout, err)
	}
	return captured.String(), err
}
