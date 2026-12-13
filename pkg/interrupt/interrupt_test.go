package interrupt

import (
	"context"
	"os"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRunStopsAtTimeout(t *testing.T) {
	var finished atomic.Bool
	start := time.Now()
	Run([]func(context.Context){
		func(context.Context) { time.Sleep(time.Minute) },
		func(context.Context) { finished.Store(true) },
	}, 200*time.Millisecond)
	require.Less(t, time.Since(start), 5*time.Second)
	require.True(t, finished.Load())
}

// A delegated signal runs the cleanup and returns instead of exiting, which
// would end the test binary.
func TestDelegatedSignalRunsCleanup(t *testing.T) {
	var calls atomic.Int32
	unregister := OnInterrupt(func(context.Context) { calls.Add(1) })
	release := Delegate(syscall.SIGTERM)
	t.Cleanup(release)

	handle(syscall.SIGTERM, make(chan os.Signal))
	handle(syscall.SIGTERM, make(chan os.Signal))
	require.Equal(t, int32(2), calls.Load(), "cleanup runs on every delegated signal")

	unregister()
	handle(syscall.SIGTERM, make(chan os.Signal))
	require.Equal(t, int32(2), calls.Load(), "unregistered cleanup does not run")
}

func TestHangupCleanupRunsOnlyOnHangup(t *testing.T) {
	var calls atomic.Int32
	unregister := OnHangup(func(context.Context) { calls.Add(1) })
	t.Cleanup(unregister)
	release := Delegate(os.Interrupt, hangupSignal)
	t.Cleanup(release)

	handle(os.Interrupt, make(chan os.Signal))
	require.Equal(t, int32(0), calls.Load())
	handle(hangupSignal, make(chan os.Signal))
	require.Equal(t, int32(1), calls.Load())
}

func TestRepeatedHangupWaitsForCleanup(t *testing.T) {
	done := make(chan struct{})
	sigs := make(chan os.Signal, 2)
	returned := make(chan struct{})
	go func() {
		waitForCleanup(done, sigs)
		close(returned)
	}()

	sigs <- hangupSignal
	select {
	case <-returned:
		t.Fatal("a repeated hangup should not cut the cleanup short")
	case <-time.After(200 * time.Millisecond):
	}
	sigs <- os.Interrupt
	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("a second Ctrl-C should cut the cleanup short")
	}
}

func TestExitCode(t *testing.T) {
	require.Equal(t, 130, ExitCode(syscall.SIGINT))
	require.Equal(t, 143, ExitCode(syscall.SIGTERM))
}
