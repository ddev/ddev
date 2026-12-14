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
	origCheck, origTimeout := checkDocker, dockerTimeout
	checkDocker = func() error {
		checks.Add(1)
		<-release
		return errors.New("no engine")
	}
	dockerTimeout = 100 * time.Millisecond
	t.Cleanup(func() {
		checkDocker, dockerTimeout = origCheck, origTimeout
	})

	start := time.Now()
	require.ErrorContains(t, dockerReachable(), "no answer from Docker")
	require.Less(t, time.Since(start), 5*time.Second)
	require.ErrorContains(t, dockerReachable(), "no answer from Docker")
	require.EqualValues(t, 1, checks.Load(), "a check still running is waited on, not repeated")

	close(release)
	require.EqualError(t, dockerReachable(), "no engine")
	require.EqualValues(t, 1, checks.Load())
	require.EqualError(t, dockerReachable(), "no engine")
	require.EqualValues(t, 2, checks.Load(), "a finished check is not reused")
}
