//go:build !windows

package globalconfig

import (
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestCloseInheritedFilesOnExec opens a file the way an inherited one is open,
// without close-on-exec, as `flock file ddev ...` leaves its lock.
func TestCloseInheritedFilesOnExec(t *testing.T) {
	fd, err := syscall.Open(filepath.Join(t.TempDir(), "lock"), syscall.O_CREAT|syscall.O_RDWR, 0644)
	require.NoError(t, err)
	t.Cleanup(func() { _ = syscall.Close(fd) })

	childFiles := func() []string {
		out, err := exec.Command("sh", "-c", "ls /dev/fd").Output()
		require.NoError(t, err)
		return strings.Fields(string(out))
	}
	require.Contains(t, childFiles(), strconv.Itoa(fd))

	closeInheritedFilesOnExec()
	require.NotContains(t, childFiles(), strconv.Itoa(fd))
}
