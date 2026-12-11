//go:build !windows

package ddevapp

import (
	"os"
	"syscall"
)

// ownedByCurrentUser reports whether dir is a directory that belongs to this user.
func ownedByCurrentUser(dir string) bool {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Getuid()
}
