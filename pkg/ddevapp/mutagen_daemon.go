package ddevapp

import (
	"bytes"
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
	"github.com/ddev/ddev/pkg/util"
	"github.com/ddev/ddev/pkg/versionconstants"
	"github.com/moby/moby/api/types/container"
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

// legacyMutagenDaemon returns the daemon of ~/.ddev_mutagen_data_directory, which
// held the sessions of every global directory before each got its own daemon.
func legacyMutagenDaemon() mutagenDaemon {
	return mutagenDaemon{DataDirectory: globalconfig.GetLegacyMutagenDataDirectory(), GlobalDirectory: globalconfig.GetStandardGlobalDdevDirLocation(), MutagenPath: globalconfig.GetMutagenPath()}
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

// mutagenDaemonRecordPath is in the project's Mutagen volume, outside the synced
// /var/www/html, so it never reaches the host. It survives `ddev stop`, belongs
// to one project on one Docker host, and goes away with the volume.
const mutagenDaemonRecordPath = "/var/www/.ddev-mutagen-daemon"

// readMutagenDaemonRecord returns the daemon recorded in the project's Mutagen volume,
// or nil without a usable record. While the web container is stopped, it needs a
// short container. Code in the web container can write the record, so it is used
// only when it names the data directory of its global directory, owned by this user.
func readMutagenDaemonRecord(app *DdevApp) *mutagenDaemon {
	volumeName := GetMutagenVolumeName(app)
	if !dockerutil.VolumeExists(volumeName) {
		return nil
	}
	readCmd := "cat " + mutagenDaemonRecordPath + " 2>/dev/null || true"
	var out string
	var err error
	if web, _ := GetContainer(app, "web"); web != nil && web.State == "running" && webContainerMountsMutagenVolume(app) {
		out, _, err = dockerutil.Exec(web.ID, readCmd, "")
	} else {
		_, out, err = dockerutil.RunSimpleContainer(versionconstants.UtilitiesImage, "read-mutagen-daemon-"+util.RandString(6), []string{"sh", "-c", readCmd}, nil, nil, []string{volumeName + ":/var/www:ro"}, "", true, false, nil, nil, nil)
	}
	if err != nil {
		util.Debug("Unable to read the Mutagen daemon record in volume %s: %v", volumeName, err)
		return nil
	}
	out = strings.TrimSpace(out)
	if out == "" {
		return nil
	}
	var d mutagenDaemon
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		util.Debug("Ignoring the Mutagen daemon record in volume %s: %v", volumeName, err)
		return nil
	}
	if !filepath.IsAbs(d.GlobalDirectory) || filepath.Clean(d.DataDirectory) != filepath.Clean(globalconfig.MutagenDataDirectoryFor(d.GlobalDirectory)) || !ownedByCurrentUser(d.DataDirectory) {
		util.Debug("Ignoring the Mutagen daemon record in volume %s: %s", volumeName, out)
		return nil
	}
	d.MutagenPath = globalconfig.GetMutagenPath()
	return &d
}

// otherMutagenDaemon finds the daemon recorded in the project's Mutagen volume,
// or falls back to the legacy daemon for projects started before each global
// directory had its own daemon. It reports whether that daemon is another one.
func otherMutagenDaemon(app *DdevApp) (mutagenDaemon, bool, error) {
	d := legacyMutagenDaemon()
	if recorded := readMutagenDaemonRecord(app); recorded != nil {
		d = *recorded
	}
	if d.isCurrent() || !d.hasSessions() {
		return d, false, nil
	}
	if !fileutil.FileExists(d.MutagenPath) {
		if err := DownloadMutagenIfNeeded(); err != nil {
			return d, false, err
		}
	}
	return d, true, nil
}

// hasSessions reports whether the daemon's data directory holds any sync session,
// without starting the daemon.
func (d mutagenDaemon) hasSessions() bool {
	entries, err := os.ReadDir(filepath.Join(d.DataDirectory, "sessions"))
	return err == nil && len(entries) > 0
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

// recordMutagenDaemon writes this global directory's daemon into the project's
// Mutagen volume, so that another global directory can find the session.
func recordMutagenDaemon(app *DdevApp, web *container.Summary) error {
	current := currentMutagenDaemon()
	var err error
	if current.DataDirectory, err = filepath.Abs(current.DataDirectory); err != nil {
		return err
	}
	if current.GlobalDirectory, err = filepath.Abs(current.GlobalDirectory); err != nil {
		return err
	}
	content, err := json.Marshal(current)
	if err != nil {
		return err
	}
	_, stderr, err := dockerutil.ExecWithStdin(web.ID, "cat > "+mutagenDaemonRecordPath, "", bytes.NewReader(content))
	if err != nil {
		return fmt.Errorf("%w: %s", err, stderr)
	}
	return nil
}

// prepareMutagenHandoff looks for the project's sync session in another daemon,
// which exists after an upgrade that gave this global directory its own daemon,
// or when another global directory started the project. It returns that daemon
// when its session can be moved here without a new sync, and otherwise ends the
// session there, so that two daemons never sync the same project.
func prepareMutagenHandoff(app *DdevApp) (*mutagenDaemon, error) {
	if MutagenSyncExists(app) {
		// An older DDEV may have started the project again in the legacy daemon.
		return nil, endLegacyMutagenSession(app)
	}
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
		return nil, other.endSession(app, syncName, session)
	}
	return &other, nil
}

// endLegacyMutagenSession ends the project's session in the legacy daemon while
// this daemon has one too, as after an older DDEV started the project again.
func endLegacyMutagenSession(app *DdevApp) error {
	legacy := legacyMutagenDaemon()
	if legacy.isCurrent() || !legacy.hasSessions() {
		return nil
	}
	if !fileutil.FileExists(legacy.MutagenPath) {
		return nil
	}
	syncName := MutagenSyncName(app.Name)
	wasRunning := legacy.isRunning()
	defer legacy.release(wasRunning)
	session, err := legacy.syncSession(syncName)
	if err != nil {
		return fmt.Errorf("unable to check for Mutagen sync session '%s' in %s: %w", syncName, legacy.DataDirectory, err)
	}
	if session == nil {
		return nil
	}
	util.Debug("Ending Mutagen sync session '%s' in %s, because %s has one too", syncName, legacy.DataDirectory, globalconfig.GetMutagenDataDirectory())
	return legacy.endSession(app, syncName, session)
}

// endSession terminates the daemon's session, after bringing it up to date
// while the web container runs.
func (d *mutagenDaemon) endSession(app *DdevApp, syncName string, session map[string]any) error {
	if paused, _ := session["paused"].(bool); !paused {
		if web, _ := GetContainer(app, "web"); web != nil && web.State == "running" {
			if err := d.flush(syncName); err != nil {
				util.Debug("Unable to flush Mutagen sync session '%s' in %s: %v", syncName, d.DataDirectory, err)
			}
		}
	}
	if _, err := d.run("sync", "terminate", syncName); err != nil {
		return fmt.Errorf("unable to end Mutagen sync session '%s' in %s: %w", syncName, d.DataDirectory, err)
	}
	return nil
}

// mutagenHandoffBlocker returns why another daemon's session can't be moved
// here, using the checks of CheckMutagenVolumeSyncCompatibility().
func mutagenHandoffBlocker(app *DdevApp, other mutagenDaemon, session map[string]any) string {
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
		// The legacy daemon could have any global directory's hash.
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
