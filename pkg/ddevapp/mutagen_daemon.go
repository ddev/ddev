package ddevapp

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"

	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/util"
)

// mutagenDaemon is a Mutagen daemon, reached through its data directory
// with the binary that belongs to it.
type mutagenDaemon struct {
	DataDirectory   string `json:"data_directory"`
	GlobalDirectory string `json:"global_directory"`
	MutagenPath     string `json:"-"`
	// restarted is set when run() restarted the daemon with MutagenPath
	restarted bool
}

// currentMutagenDaemon returns the daemon of the global DDEV directory in use.
func currentMutagenDaemon() mutagenDaemon {
	return mutagenDaemon{DataDirectory: globalconfig.GetMutagenDataDirectory(), GlobalDirectory: globalconfig.GetGlobalDdevDirLocation(), MutagenPath: globalconfig.GetMutagenPath()}
}

// homeMutagenDaemon returns the daemon of ~/.ddev_mutagen_data_directory. Its binary is
// the standard global directory's; without one, the daemon was started by this DDEV.
func homeMutagenDaemon() mutagenDaemon {
	d := mutagenDaemon{DataDirectory: globalconfig.GetHomeMutagenDataDirectory(), GlobalDirectory: globalconfig.GetStandardGlobalDdevDirLocation(), MutagenPath: globalconfig.GetStandardMutagenPath()}
	if !fileutil.FileExists(d.MutagenPath) {
		d.MutagenPath = globalconfig.GetMutagenPath()
	}
	return d
}

func (d mutagenDaemon) isCurrent() bool {
	same, _ := fileutil.IsSameFile(d.DataDirectory, globalconfig.GetMutagenDataDirectory())
	return same
}

// run runs a Mutagen command against the daemon and returns its stdout.
// A daemon from another Mutagen version refuses commands, so it is restarted once.
func (d *mutagenDaemon) run(args ...string) (string, error) {
	out, err := d.runOnce(args...)
	if err != nil && strings.Contains(err.Error(), "version mismatch") {
		util.Debug("Restarting Mutagen daemon in %s after a version mismatch", d.DataDirectory)
		_, _ = d.runOnce("daemon", "stop")
		d.restarted = true
		out, err = d.runOnce(args...)
	}
	return out, err
}

func (d mutagenDaemon) runOnce(args ...string) (string, error) {
	cmd := exec.HostCommand(d.MutagenPath, args...)
	cmd.Env = append(cmd.Env, "MUTAGEN_DATA_DIRECTORY="+d.DataDirectory)
	out, err := cmd.Output()
	if err != nil {
		if exitErr, ok := errors.AsType[*osexec.ExitError](err); ok {
			err = fmt.Errorf("mutagen %v failed with MUTAGEN_DATA_DIRECTORY=%s: %v: %s", args, d.DataDirectory, err, strings.TrimSpace(string(exitErr.Stderr)))
		}
	}
	return string(out), err
}

// flush resumes the session first, because Mutagen refuses to flush a session
// that isn't connected yet, as after the daemon has just started.
func (d *mutagenDaemon) flush(syncName string) error {
	_, err := d.run("sync", "resume", syncName)
	if err == nil {
		_, err = d.run("sync", "flush", syncName)
	}
	return err
}

// syncSession returns the daemon's sync session with this name, or nil if it has none.
func (d *mutagenDaemon) syncSession(syncName string) (map[string]any, error) {
	out, err := d.run("sync", "list", "--template", "{{ json (index . 0) }}", syncName)
	if err != nil {
		if strings.Contains(err.Error(), "did not match any sessions") || strings.Contains(err.Error(), "unable to locate requested sessions") {
			return nil, nil
		}
		return nil, err
	}
	session := make(map[string]any)
	if err = json.Unmarshal([]byte(out), &session); err != nil {
		return nil, fmt.Errorf("failed to unmarshal Mutagen sync list results '%v': %v", out, err)
	}
	return session, nil
}

// stopIfIdle stops a daemon that holds no sessions any more; a later Mutagen command restarts it.
func (d *mutagenDaemon) stopIfIdle() {
	out, err := d.run("sync", "list", "--template", "{{ len . }}")
	if err == nil && strings.TrimSpace(out) == "0" {
		_, _ = d.run("daemon", "stop")
	}
}

// mutagenDaemonRecord is shared by this user's global configurations. It survives
// container removal and never takes the daemon address from project files.
func mutagenDaemonRecord(app *DdevApp) (string, error) {
	_, host, err := dockerutil.GetDockerContextNameAndHost()
	if err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	key := sha256.Sum256([]byte(host + "\x00" + app.Name))
	return filepath.Join(home, ".ddev_mutagen_daemons", fmt.Sprintf("%x", key)), nil
}

// otherMutagenDaemon finds the custom daemon holding a session, or falls back
// to the home daemon for projects started before custom daemons were introduced.
func otherMutagenDaemon(app *DdevApp) (mutagenDaemon, bool, error) {
	path, err := mutagenDaemonRecord(app)
	if err != nil {
		return mutagenDaemon{}, false, err
	}
	d := homeMutagenDaemon()
	if content, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(content, &d); err != nil {
			return d, false, fmt.Errorf("unable to read the Mutagen daemon record %s: %w", path, err)
		}
		d.MutagenPath = globalconfig.GetMutagenPath()
	} else if !os.IsNotExist(err) {
		return d, false, err
	}
	if d.isCurrent() || !fileutil.IsDirectory(d.DataDirectory) {
		return d, false, nil
	}
	if !fileutil.FileExists(d.MutagenPath) {
		if err := DownloadMutagenIfNeeded(); err != nil {
			return d, false, err
		}
	}
	return d, true, nil
}

// isRunning reports whether the daemon runs, without starting it.
func (d mutagenDaemon) isRunning() bool {
	cmd := exec.HostCommand(d.MutagenPath, "sync", "list", "--template", "")
	cmd.Env = append(cmd.Env, "MUTAGEN_DATA_DIRECTORY="+d.DataDirectory, "MUTAGEN_DISABLE_AUTOSTART=1")
	out, err := cmd.CombinedOutput()
	return err == nil || strings.Contains(string(out), "version mismatch")
}

// release stops the daemon if DDEV started it, so it never keeps running from a binary
// of another global directory, or if it has no sessions left.
func (d *mutagenDaemon) release(wasRunning bool) {
	if !wasRunning || d.restarted {
		_, _ = d.runOnce("daemon", "stop")
		return
	}
	d.stopIfIdle()
}

// recordMutagenDaemon tracks custom daemons even while the project is stopped.
func recordMutagenDaemon(app *DdevApp) error {
	current := currentMutagenDaemon()
	if current.DataDirectory == globalconfig.GetHomeMutagenDataDirectory() {
		return forgetMutagenDaemon(app)
	}
	path, err := mutagenDaemonRecord(app)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	current.DataDirectory, err = filepath.Abs(current.DataDirectory)
	if err != nil {
		return err
	}
	content, err := json.Marshal(current)
	if err != nil {
		return err
	}
	return nodeps.WriteFileAtomic(path, content, 0600)
}

func forgetMutagenDaemon(app *DdevApp) error {
	path, err := mutagenDaemonRecord(app)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// prepareMutagenHandoff looks for the project's sync session in another daemon,
// which exists after an upgrade that gave this global directory its own daemon,
// or when another global directory started the project. It returns that daemon
// when its session can be moved here without a new sync, and otherwise ends the
// session there, so that two daemons never sync the same project.
func prepareMutagenHandoff(app *DdevApp) (*mutagenDaemon, error) {
	other, ok, err := otherMutagenDaemon(app)
	if err != nil || !ok {
		return nil, err
	}
	syncName := MutagenSyncName(app.Name)
	wasRunning := other.isRunning()
	defer other.release(wasRunning)
	session, err := other.syncSession(syncName)
	if err != nil {
		return nil, fmt.Errorf("unable to check for Mutagen sync session '%s' in %s: %w", syncName, other.DataDirectory, err)
	}
	if session == nil {
		return nil, nil
	}
	if reason := mutagenHandoffBlocker(app, other, session); reason != "" {
		util.Debug("Ending Mutagen sync session '%s' in %s: %s", syncName, other.DataDirectory, reason)
		if paused, _ := session["paused"].(bool); !paused {
			if web, _ := GetContainer(app, "web"); web != nil && web.State == "running" {
				if err := other.flush(syncName); err != nil {
					util.Debug("Unable to flush Mutagen sync session '%s' in %s: %v", syncName, other.DataDirectory, err)
				}
			}
		}
		if _, err := other.run("sync", "terminate", syncName); err != nil {
			return nil, fmt.Errorf("unable to end Mutagen sync session '%s' in %s: %w", syncName, other.DataDirectory, err)
		}
		return nil, nil
	}
	return &other, nil
}

// mutagenHandoffBlocker returns why another daemon's session can't be moved
// here, using the checks of CheckMutagenVolumeSyncCompatibility().
func mutagenHandoffBlocker(app *DdevApp, other mutagenDaemon, session map[string]any) string {
	if MutagenSyncExists(app) {
		return "this global directory already has a session"
	}
	labels, _ := session["labels"].(map[string]any)
	sessionLabel, _ := labels[mutagenSignatureLabelName].(string)
	sessionHash, _ := labels[mutagenConfigFileHashLabelName].(string)
	volumeLabel, err := GetMutagenVolumeLabel(app)
	if err != nil || volumeLabel == "" {
		return "no Mutagen volume with a label exists"
	}
	_, prefix := GetDefaultMutagenVolumeSignature(app)
	if sessionLabel != volumeLabel || !strings.HasPrefix(volumeLabel, prefix) {
		return fmt.Sprintf("session label '%s' does not match volume label '%s'", sessionLabel, volumeLabel)
	}
	hash, err := mutagenConfigFileHash(app, other.GlobalDirectory)
	if err != nil || sessionHash != hash {
		// Before custom daemons, the home daemon could have a custom directory's hash.
		hash, err = GetMutagenConfigFileHash(app)
		if err != nil || sessionHash != hash {
			return "the session was created with another mutagen.yml or global directory"
		}
	}
	alpha, _ := session["alpha"].(map[string]any)
	sessionRoot, _ := alpha["path"].(string)
	if !sessionRootMatches(sessionRoot, app.AppRoot) {
		return "the session does not sync the project's directory"
	}
	return ""
}

// handOffMutagenSync brings the other daemon's session up to date while the
// web container runs, then ends it. A new session here then finds identical
// files on both sides, so nothing is copied again. If the flush fails, the
// session is still ended, and on the next start the volume without a session
// is rebuilt from the project.
func handOffMutagenSync(app *DdevApp, other mutagenDaemon) error {
	syncName := MutagenSyncName(app.Name)
	util.Debug("Moving Mutagen sync session '%s' from %s to %s", syncName, other.DataDirectory, globalconfig.GetMutagenDataDirectory())
	wasRunning := other.isRunning()
	err := other.flush(syncName)
	_, terminateErr := other.run("sync", "terminate", syncName)
	other.release(wasRunning)
	if terminateErr != nil {
		return fmt.Errorf("unable to end Mutagen sync session '%s' in %s: %v", syncName, other.DataDirectory, terminateErr)
	}
	if err != nil {
		return fmt.Errorf("unable to bring Mutagen sync session '%s' in %s up to date, so it was ended; run 'ddev restart' to sync the project again: %v", syncName, other.DataDirectory, err)
	}
	return nil
}

// withOtherMutagenSession runs fn when another global directory's daemon, as
// otherMutagenDaemon() finds it, holds the project's sync session. That happens
// when another global directory started the project. It reports whether one did.
func withOtherMutagenSession(app *DdevApp, fn func(other *mutagenDaemon, session map[string]any) error) (bool, error) {
	other, ok, err := otherMutagenDaemon(app)
	if err != nil || !ok {
		return false, err
	}
	wasRunning := other.isRunning()
	defer other.release(wasRunning)
	session, err := other.syncSession(MutagenSyncName(app.Name))
	if err != nil || session == nil {
		return false, err
	}
	util.Debug("Using Mutagen sync session '%s' in %s", MutagenSyncName(app.Name), other.DataDirectory)
	return true, fn(&other, session)
}
