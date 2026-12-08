//go:build !windows

package globalconfig

import (
	"os"
	"strconv"
	"syscall"
)

// closeInheritedFilesOnExec keeps files that DDEV inherited, such as the lock
// of `flock file ddev ...`, from reaching the processes DDEV starts. Go opens
// its own files close-on-exec, but leaves inherited ones open in children.
func closeInheritedFilesOnExec() {
	entries, err := os.ReadDir("/dev/fd")
	if err != nil {
		return
	}
	for _, entry := range entries {
		fd, err := strconv.Atoi(entry.Name())
		if err != nil || fd <= 2 {
			continue
		}
		syscall.CloseOnExec(fd)
	}
}
