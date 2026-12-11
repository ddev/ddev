package ddevapp

import "github.com/ddev/ddev/pkg/fileutil"

// ownedByCurrentUser reports only whether dir is a directory: Windows has no
// Unix owner to compare, so the record must still name its global directory's data directory.
func ownedByCurrentUser(dir string) bool {
	return fileutil.IsDirectory(dir)
}
