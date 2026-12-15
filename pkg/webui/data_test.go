package webui

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDockerReachableTimesOut(t *testing.T) {
	var checks atomic.Int32
	release := make(chan struct{})
	origCheck, origTimeout, origTimer := checkDocker, dockerTimeout, dockerTimer
	checkDocker = func() error {
		checks.Add(1)
		<-release
		return errors.New("no engine")
	}
	dockerTimeout = 100 * time.Millisecond
	t.Cleanup(func() {
		checkDocker, dockerTimeout, dockerTimer = origCheck, origTimeout, origTimer
	})

	start := time.Now()
	require.ErrorContains(t, dockerReachable(), "no answer from Docker")
	require.Less(t, time.Since(start), 5*time.Second)
	require.ErrorContains(t, dockerReachable(), "no answer from Docker")
	require.EqualValues(t, 1, checks.Load(), "a check still running is waited on, not repeated")

	// Release the check only once the next call is waiting on it, or the
	// check could finish first and that call would start another.
	waiting := make(chan struct{})
	dockerTimer = func(d time.Duration) <-chan time.Time {
		close(waiting)
		return time.After(d)
	}
	dockerTimeout = time.Minute
	result := make(chan error, 1)
	go func() { result <- dockerReachable() }()
	<-waiting
	dockerTimer = time.After
	close(release)
	require.EqualError(t, <-result, "no engine")
	require.EqualValues(t, 1, checks.Load())
	require.EqualError(t, dockerReachable(), "no engine")
	require.EqualValues(t, 2, checks.Load(), "a finished check is not reused")
}
