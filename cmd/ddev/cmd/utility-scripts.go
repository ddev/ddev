package cmd

import (
	"os"
	"strings"

	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/util"
)

// writeEmbeddedScript writes the embedded scripts/<name> to a new temporary
// file that only the user can read, and returns the path to pass to bash,
// plus a function that removes the file. The script isn't passed with
// `bash -c`, because git-bash on Windows cuts a command-line argument
// at about 8 KB.
func writeEmbeddedScript(name string) (string, func(), error) {
	script, err := bundledAssets.ReadFile("scripts/" + name)
	if err != nil {
		return "", nil, err
	}
	f, err := os.CreateTemp("", "ddev-"+strings.TrimSuffix(name, ".sh")+"-*.sh")
	if err != nil {
		return "", nil, err
	}
	removeScript := func() { _ = os.Remove(f.Name()) }
	_, err = f.Write(script)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		removeScript()
		return "", nil, err
	}
	scriptPath := f.Name()
	if nodeps.IsWindows() {
		scriptPath = util.WindowsPathToCygwinPath(scriptPath)
	}
	return scriptPath, removeScript, nil
}
