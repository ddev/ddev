//go:build !windows

package cmd

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestStopProvider(t *testing.T) {
	for _, tc := range []struct {
		name             string
		script           string
		timeout          time.Duration
		secondSignal     os.Signal
		wantCleanup      bool
		wantExit         int
		wantLeftoverGone bool
	}{
		{name: "runs cleanup", script: `trap 'touch "$1"; exit 0' TERM`, timeout: 5 * time.Second, wantCleanup: true},
		{name: "cleanup exits with signal status", script: `trap 'touch "$1"; exit 143' TERM`, timeout: 5 * time.Second, wantCleanup: true, wantExit: 143},
		{name: "kills an unresponsive provider", script: `trap '' TERM`, timeout: 100 * time.Millisecond, wantExit: -1},
		{name: "second Ctrl+C kills at once", script: `trap '' TERM`, timeout: 5 * time.Second, secondSignal: os.Interrupt, wantExit: -1},
		{name: "second SIGHUP waits for cleanup", script: `trap 'sleep 0.5; touch "$1"; exit 0' TERM`, timeout: 5 * time.Second, secondSignal: syscall.SIGHUP, wantCleanup: true},
		{name: "kills a child left behind", script: `(trap '' TERM; exec sleep 100) & echo $! > "$1"`, timeout: 5 * time.Second, wantExit: -1, wantLeftoverGone: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			marker := filepath.Join(t.TempDir(), "marker")
			cmd := exec.Command("sh", "-c", tc.script+`; echo ready; while :; do sleep 1; done`, "provider", marker)
			setProcessGroupAttr(cmd)
			stdout, err := cmd.StdoutPipe()
			require.NoError(t, err)
			require.NoError(t, cmd.Start())
			t.Cleanup(func() { killProcessTree(cmd) })
			line, err := bufio.NewReader(stdout).ReadString('\n')
			require.NoError(t, err)
			require.Equal(t, "ready\n", line)
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()

			signals := make(chan os.Signal, 1)
			if tc.secondSignal != nil {
				signals <- tc.secondSignal
			}
			started := time.Now()
			_ = stopProvider(cmd, done, signals, tc.timeout)
			require.Less(t, time.Since(started), 2*time.Second)
			require.Equal(t, tc.wantExit, cmd.ProcessState.ExitCode())
			if tc.wantCleanup {
				require.FileExists(t, marker)
			}
			if tc.wantLeftoverGone {
				b, err := os.ReadFile(marker)
				require.NoError(t, err)
				pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
				require.NoError(t, err)
				require.Eventually(t, func() bool {
					return syscall.Kill(pid, 0) == syscall.ESRCH
				}, 2*time.Second, 50*time.Millisecond)
			}
		})
	}
}

// TestKillProviderDuringFork checks that no child survives when the provider
// is killed while starting one. The race is intermittent, so try it repeatedly.
func TestKillProviderDuringFork(t *testing.T) {
	for range 30 {
		cmd := exec.Command("bash", "-c", "echo ready\nsleep 100\n:")
		setProcessGroupAttr(cmd)
		stdout, err := cmd.StdoutPipe()
		require.NoError(t, err)
		require.NoError(t, cmd.Start())
		t.Cleanup(func() { killProcessTree(cmd) })
		_, err = bufio.NewReader(stdout).ReadString('\n')
		require.NoError(t, err)
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()

		require.Error(t, killProvider(cmd, done))
		require.Eventually(t, func() bool {
			return syscall.Kill(-cmd.Process.Pid, 0) == syscall.ESRCH
		}, 2*time.Second, 10*time.Millisecond, "a child outlived the provider")
	}
}
