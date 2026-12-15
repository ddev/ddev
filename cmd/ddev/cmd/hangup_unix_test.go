//go:build !windows

package cmd

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/stretchr/testify/require"
)

// TestHangupStopsForegroundCommand closes the terminal of `ddev exec` and
// `ddev ssh`, and checks that only the command running in the foreground
// there stops.
func TestHangupStopsForegroundCommand(t *testing.T) {
	site := TestSites[0]
	t.Cleanup(site.Chdir())
	out, err := exec.Command(DdevBin, "start", "-y").CombinedOutput()
	require.NoError(t, err, "output=%s", out)
	app, err := ddevapp.NewApp(site.Dir, false)
	require.NoError(t, err)
	web := ddevapp.GetContainerName(app, "web")
	// php-fpm may still be starting when `ddev start` returns.
	require.Eventually(t, func() bool { return countProcesses(t, web, "php-fpm: master process.*") == 1 }, 30*time.Second, 200*time.Millisecond, "the web container should run php-fpm")

	tests := []struct {
		name    string
		args    []string
		input   string
		keepArg string
	}{
		{name: "exec", args: []string{"exec", "sleep", "301"}},
		{name: "ssh", args: []string{"ssh"}, input: "nohup sleep 302 >/dev/null 2>&1 &\nsleep 301\n", keepArg: "302"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cmd, ptmx, _ := startOnPty(t, web, tc.args...)
			if tc.input != "" {
				_, err = io.WriteString(ptmx, tc.input)
				require.NoError(t, err)
			}
			require.Eventually(t, func() bool { return countProcesses(t, web, "sleep 301") == 1 }, time.Minute, 200*time.Millisecond, "sleep 301 never started")

			// Closing ptmx would not hang up while the reader blocks on it, so
			// signal ddev's process group as the kernel does, and again as the
			// shell that ran ddev does.
			require.NoError(t, syscall.Kill(-cmd.Process.Pid, syscall.SIGHUP))
			time.Sleep(5 * time.Millisecond)
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGHUP)

			require.Eventually(t, func() bool { return countProcesses(t, web, "sleep 301") == 0 }, 15*time.Second, 200*time.Millisecond, "the foreground command kept running after the terminal closed")
			if tc.keepArg != "" {
				require.Equal(t, 1, countProcesses(t, web, "sleep "+tc.keepArg), "a nohup job should survive the hangup")
			}
			require.Equal(t, 1, countProcesses(t, web, "php-fpm: master process.*"), "php-fpm should not be affected")
		})
	}

	t.Run("Ctrl-C handled by the command", func(t *testing.T) {
		cmd, ptmx, output := startOnPty(t, web, "exec", "--raw", "bash", "-c", "trap 'echo caught' INT; sleep 303; echo done")
		exited := make(chan error, 1)
		go func() { exited <- cmd.Wait() }()
		require.Eventually(t, func() bool { return countProcesses(t, web, "sleep 303") == 1 }, time.Minute, 200*time.Millisecond, "sleep 303 never started")
		_, err := io.WriteString(ptmx, "\x03")
		require.NoError(t, err)
		select {
		case err = <-exited:
			require.NoError(t, err, "the command should go on after handling Ctrl-C and exit 0; output=%q", output())
		case <-time.After(30 * time.Second):
			t.Fatalf("ddev did not exit; output=%q", output())
		}
		require.Contains(t, output(), "done")
	})
}

// startOnPty runs ddev with args on a new terminal and returns it with a
// function that returns what ddev has written to it so far.
func startOnPty(t *testing.T, web string, args ...string) (*exec.Cmd, *os.File, func() string) {
	t.Helper()
	cmd := exec.Command(DdevBin, args...)
	ptmx, err := pty.Start(cmd)
	require.NoError(t, err)
	var mu sync.Mutex
	var output bytes.Buffer
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = ptmx.Close()
		_, _, _ = dockerutil.Exec(web, "pkill -f '^sleep 30[123]$'; true", "")
		mu.Lock()
		defer mu.Unlock()
		t.Logf("ddev %v output=%q", args, output.String())
	})
	go func() {
		buf := make([]byte, 4096)
		for {
			n, readErr := ptmx.Read(buf)
			mu.Lock()
			output.Write(buf[:n])
			mu.Unlock()
			if readErr != nil {
				return
			}
		}
	}()
	return cmd, ptmx, func() string {
		mu.Lock()
		defer mu.Unlock()
		return output.String()
	}
}

// countProcesses returns how many processes in container have a command line
// that matches the basic regular expression cmdline as a whole.
func countProcesses(t *testing.T, container, cmdline string) int {
	t.Helper()
	out, _, err := dockerutil.Exec(container, `for f in /proc/[0-9]*/cmdline; do tr '\0' ' ' <"$f" 2>/dev/null; echo; done | grep -cx '`+cmdline+` *' || true`, "")
	require.NoError(t, err)
	n, err := strconv.Atoi(strings.TrimSpace(out))
	require.NoError(t, err)
	return n
}
