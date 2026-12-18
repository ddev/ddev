package ddevapp

import (
	"context"
	"errors"
	"fmt"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/output"
	"github.com/ddev/ddev/pkg/util"
)

// mutagenDataDirectoryLabelName labels a Mutagen volume with its daemon's data directory.
const mutagenDataDirectoryLabelName = `com.ddev.mutagen-data-directory`

// MigrateLegacyMutagenData moves the sessions from before v1.26.0 into the standard global directory.
func MigrateLegacyMutagenData() {
	if !fileutil.IsDirectory(globalconfig.GetLegacyMutagenDataDirectory()) {
		return
	}
	// A temporary global directory would delete the sessions with itself
	if globalconfig.GetGlobalDdevDirLocation() != globalconfig.GetStandardGlobalDdevDirLocation() {
		return
	}
	defer dockerutil.AcquireGlobalLock("Mutagen data migration")()
	// Fails if another command just moved it
	legacy, err := filepath.EvalSymlinks(globalconfig.GetLegacyMutagenDataDirectory())
	if err != nil {
		return
	}
	dataDir := globalconfig.GetMutagenDataDirectory()
	if same, _ := fileutil.IsSameFile(legacy, dataDir); same {
		return
	}
	// A dangling link would break a downgrade
	defer func() { _ = os.Remove(globalconfig.GetLegacyMutagenDataDirectory()) }()

	// If the move fails, changes that aren't on the host yet would be lost
	noStart := []string{"MUTAGEN_DISABLE_AUTOSTART=1"}
	out, _ := runMutagen(legacy, noStart, "sync", "list", "--template", `{{range .}}{{if not .Paused}}{{.Name}} {{end}}{{end}}`)
	synced := strings.Fields(out)
	if len(synced) > 0 {
		output.UserErr.Printf("Syncing %s before moving Mutagen data to %s", strings.Join(synced, ", "), dataDir)
	}
	// A flush never ends while the web container is frozen
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, name := range synced {
		if _, err := runMutagenContext(ctx, legacy, noStart, "sync", "flush", name); err != nil {
			util.Debug("Unable to flush Mutagen session %s: %v", name, err)
		}
	}

	_, stopErr := runMutagen(legacy, nil, "daemon", "stop")
	if sessions, _ := os.ReadDir(filepath.Join(dataDir, "sessions")); len(sessions) > 0 {
		err = fmt.Errorf("%s already has sync sessions", dataDir)
	} else {
		err = retryWhileDaemonExits(func() error {
			// Another ddev command can start it again
			StopMutagenDaemon(dataDir)
			if err := os.RemoveAll(dataDir); err != nil {
				return err
			}
			// Its parent in the user cache directory can be missing
			if err := os.MkdirAll(filepath.Dir(dataDir), 0755); err != nil {
				return err
			}
			return os.Rename(legacy, dataDir)
		})
	}
	if err != nil {
		util.Debug("Unable to move %s to %s: %v", legacy, dataDir, err)
		// The projects sync again from the host
		if len(synced) > 0 {
			util.Warning("Mutagen sync stopped for these projects, run `ddev restart` for each: %s", strings.Join(synced, ", "))
		}
		if err = retryWhileDaemonExits(func() error { return os.RemoveAll(legacy) }); err != nil {
			util.Warning("Unable to remove the old Mutagen data directory %s: %v", legacy, err)
		}
		return
	}
	util.Debug("Moved %s to %s", legacy, dataDir)
	// Running projects were syncing
	if stopErr == nil {
		err = retryWhileDaemonExits(func() error {
			_, err := runMutagen(dataDir, nil, "sync", "list")
			return err
		})
		if err != nil {
			util.Warning("Mutagen isn't syncing, run `ddev restart` for each running project: %v", err)
		}
	}
}

// retryWhileDaemonExits retries f, because a stopped daemon holds its files a little longer.
func retryWhileDaemonExits(f func() error) error {
	err := f()
	// A move to another disk can't succeed
	for start := time.Now(); err != nil && !errors.Is(err, syscall.EXDEV) && time.Since(start) < 10*time.Second; {
		time.Sleep(100 * time.Millisecond)
		err = f()
	}
	return err
}

// otherMutagenDataDirectory returns the data directory of the volume's daemon, if it isn't this one and has sessions.
func otherMutagenDataDirectory(volumeLabels map[string]string) (string, bool) {
	dataDir := volumeLabels[mutagenDataDirectoryLabelName]
	// The volume is from before v1.26.0, or is gone
	if dataDir == "" {
		dataDir = globalconfig.GetLegacyMutagenDataDirectory()
		if !fileutil.IsDirectory(dataDir) {
			dataDir = globalconfig.MutagenDataDirectoryFor(globalconfig.GetStandardGlobalDdevDirLocation())
		}
	}
	same, _ := fileutil.IsSameFile(dataDir, globalconfig.GetMutagenDataDirectory())
	return dataDir, !same && fileutil.IsDirectory(filepath.Join(dataDir, "sessions"))
}

// endOtherMutagenSync flushes the project's session in another daemon, then pauses or terminates it.
func endOtherMutagenSync(app *DdevApp, action string) error {
	volumeLabels, volumeErr := dockerutil.VolumeLabels(GetMutagenVolumeName(app))
	if _, ok := otherMutagenDataDirectory(volumeLabels); !ok {
		return nil
	}
	if err := DownloadMutagenIfNeeded(); err != nil {
		return err
	}
	// The download can move the data directory from before v1.26.0 here
	dataDir, ok := otherMutagenDataDirectory(volumeLabels)
	if !ok {
		return nil
	}
	name := MutagenSyncName(app.Name)
	list := []string{"sync", "list", "--template", fmt.Sprintf(`{{range .}}{{if eq .Name %q}}{{if .Paused}}paused{{else}}active{{end}}{{end}}{{end}}`, name)}
	noStart := []string{"MUTAGEN_DISABLE_AUTOSTART=1"}
	state, err := runMutagen(dataDir, noStart, list...)
	if err != nil {
		// A busy daemon can miss Mutagen's 500 ms timeout
		state, err = runMutagen(dataDir, noStart, list...)
	}
	if err != nil && volumeErr != nil {
		// Usually a new project, not worth starting a daemon
		return nil
	}
	if err != nil {
		// It must not keep running from this global directory's binary
		StopMutagenDaemon(dataDir)
		defer StopMutagenDaemon(dataDir)
		if state, err = runMutagen(dataDir, nil, list...); err != nil {
			return err
		}
	}
	if state == "" {
		return nil
	}
	util.Debug("Mutagen session %s in %s is %s, %s it", name, dataDir, state, action)

	var flushErr error
	if web, err := GetContainer(app, "web"); err == nil && web.State == "running" && state == "active" {
		// resume waits until a new daemon has connected
		if _, flushErr = runMutagen(dataDir, nil, "sync", "resume", name); flushErr == nil {
			_, flushErr = runMutagen(dataDir, nil, "sync", "flush", name)
		}
		if flushErr != nil {
			action = "pause"
		}
	}
	_, err = runMutagen(dataDir, nil, "sync", action, name)
	return errors.Join(flushErr, err)
}

// runMutagen runs Mutagen with the given data directory and returns its trimmed stdout.
func runMutagen(dataDir string, env []string, args ...string) (string, error) {
	return runMutagenContext(context.Background(), dataDir, env, args...)
}

// runMutagenContext is runMutagen that ends when ctx does.
func runMutagenContext(ctx context.Context, dataDir string, env []string, args ...string) (string, error) {
	c := osexec.CommandContext(ctx, globalconfig.GetMutagenPath(), args...)
	c.Env = append(append(os.Environ(), "MUTAGEN_DATA_DIRECTORY="+dataDir), env...)
	out, err := c.Output()
	if exitErr, ok := errors.AsType[*osexec.ExitError](err); ok {
		err = fmt.Errorf("mutagen %s failed for %s: %v: %s", strings.Join(args, " "), dataDir, err, strings.TrimSpace(string(exitErr.Stderr)))
	}
	return strings.TrimSpace(string(out)), err
}
