package ddevapp

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"text/template"
	"time"

	ddevImages "github.com/ddev/ddev/pkg/docker"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/util"
	"github.com/docker/compose/v5/cmd/display"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/api/types/container"
)

// SSHAuthName is the "machine name" of the ddev-ssh-agent docker-compose service
const SSHAuthName = "ddev-ssh-agent"

// sshAgentUpstreamLabel records the upstream socket a ddev-ssh-agent container
// relays to, so a changed ssh_agent_upstream recreates the container.
const sshAgentUpstreamLabel = "com.ddev.ssh-agent-upstream"

// hostServicesSSHAuthSock is where Docker Desktop, OrbStack, Colima (started
// with --ssh-agent), and Rancher Desktop (with Lima's ssh.forwardAgent) expose
// the host's SSH agent to containers.
const hostServicesSSHAuthSock = "/run/host-services/ssh-auth.sock"

// SSHAgentUpstreamSocket returns the socket, as seen by the Docker host, that
// ddev-ssh-agent relays to when ssh_agent_upstream is set, or "" when
// ddev-ssh-agent runs its own agent.
func SSHAgentUpstreamSocket() (string, error) {
	upstream := globalconfig.DdevGlobalConfig.SSHAgentUpstream
	// Windows agents such as 1Password and OpenSSH listen on a named pipe,
	// which Windows Docker providers can't pass to a Linux container.
	if upstream != "" && nodeps.IsWindows() {
		return "", fmt.Errorf("ssh_agent_upstream=%s doesn't work on Windows, where Docker can't reach agents such as 1Password or the OpenSSH agent; run 'ddev config global --ssh-agent-upstream=\"\"' and add key files with 'ddev auth ssh'", upstream)
	}
	switch upstream {
	case "":
		return "", nil
	case "host":
		// Docker Desktop on Windows forwards no agent, and from WSL2 it binds
		// sockets from the user's distro, so $SSH_AUTH_SOCK works there.
		// Rancher Desktop keeps the same WSL2 behavior it had before.
		if ((dockerutil.IsDockerDesktop() || dockerutil.IsRancherDesktop()) && !nodeps.IsWSL2()) || dockerutil.IsOrbStack() || dockerutil.IsColima() {
			return hostServicesSSHAuthSock, nil
		}
		if dockerutil.IsLima() {
			return limaForwardedAgentSocket()
		}
		// Other macOS providers run Docker in a VM that cannot reach a host
		// socket. Apple Container relays one into each container's VM.
		if !nodeps.IsLinux() && !dockerutil.IsAppleContainer() {
			return "", fmt.Errorf("ssh_agent_upstream=host works on this OS only with Docker Desktop, OrbStack, Colima, Lima, or Rancher Desktop, which forward the host's SSH agent; use one of them or run 'ddev config global --ssh-agent-upstream=\"\"'")
		}
		sock := os.Getenv("SSH_AUTH_SOCK")
		if sock == "" {
			return "", fmt.Errorf("ssh_agent_upstream=host but SSH_AUTH_SOCK is not set; start or forward an SSH agent first")
		}
		sock, err := resolveSSHAgentSocket(sock, fmt.Sprintf("SSH_AUTH_SOCK in this shell (%s)", sock), "open a new terminal")
		if err != nil {
			return "", err
		}
		return requireSSHAgentSocketDir(sock)
	default:
		sock, _ := util.ExpandHomedir(upstream)
		if !filepath.IsAbs(sock) {
			return "", fmt.Errorf("ssh_agent_upstream must be empty, 'host', or an absolute socket path, not '%s'", upstream)
		}
		sock, err := resolveSSHAgentSocket(sock, fmt.Sprintf("ssh_agent_upstream (%s)", sock), "point ssh_agent_upstream at the current socket")
		if err != nil {
			return "", err
		}
		return requireSSHAgentSocketDir(sock)
	}
}

// ErrSSHAgentSocketStale means the upstream is a symlink to a socket that is
// gone, such as a forwarded agent's socket after VS Code or SSH reconnects.
var ErrSSHAgentSocketStale = errors.New("stale SSH agent socket")

// resolveSSHAgentSocket follows symlinks, because ddev-ssh-agent mounts the
// socket's directory, where a symlink's target is out of reach.
func resolveSSHAgentSocket(sock string, desc string, remedy string) (string, error) {
	resolved, err := filepath.EvalSymlinks(sock)
	if err == nil {
		return resolved, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("can't resolve %s: %w", desc, err)
	}
	if fi, err := os.Lstat(sock); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		target, _ := os.Readlink(sock)
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(sock), target)
		}
		// A target directory that still exists means the agent hasn't started
		// yet; a forwarded agent's directory goes away with its connection.
		if dir, err := filepath.EvalSymlinks(filepath.Dir(target)); err == nil {
			return filepath.Join(dir, filepath.Base(target)), nil
		}
		return "", fmt.Errorf("%w: %s points to %s, an agent socket that no longer exists, which happens after VS Code or SSH reconnects; %s", ErrSSHAgentSocketStale, desc, target, remedy)
	}
	// The agent hasn't created its socket yet.
	if dir, err := filepath.EvalSymlinks(filepath.Dir(sock)); err == nil {
		return filepath.Join(dir, filepath.Base(sock)), nil
	}
	return sock, nil
}

// requireSSHAgentSocketDir returns an error when the socket's directory is
// missing, because Docker would create it as a root-owned bind-mount source,
// and the agent could then no longer create its socket there.
func requireSSHAgentSocketDir(sock string) (string, error) {
	if _, err := os.Stat(filepath.Dir(sock)); err != nil {
		return "", fmt.Errorf("the SSH agent socket directory %s doesn't exist; start the agent first, or run 'ddev config global --ssh-agent-upstream=\"\"'", filepath.Dir(sock))
	}
	return sock, nil
}

// limaForwardedAgentSocket returns the socket that Lima's persistent SSH
// connection forwards the host agent to when ssh.forwardAgent is enabled.
// Its path is random and changes when the VM restarts.
func limaForwardedAgentSocket() (string, error) {
	info, err := dockerutil.GetDockerClientInfo()
	if err != nil {
		return "", err
	}
	instance := strings.TrimPrefix(info.Name, "lima-")
	out, err := exec.RunHostCommand("limactl", "shell", instance, "printenv", "SSH_AUTH_SOCK")
	sock := strings.TrimSpace(out)
	if err != nil || sock == "" {
		return "", fmt.Errorf("the Lima instance '%s' does not forward an SSH agent; enable it with 'limactl edit %s --set .ssh.forwardAgent=true', or run 'ddev config global --ssh-agent-upstream=\"\"'", instance, instance)
	}
	return sock, nil
}

// CheckSSHAgentUpstreamListening returns an error when no agent accepts
// connections on the upstream socket. A socket a provider forwards with "host"
// is inside its VM, so it can't be checked from here.
func CheckSSHAgentUpstreamListening(upstream string) error {
	if globalconfig.DdevGlobalConfig.SSHAgentUpstream == "host" &&
		(upstream == hostServicesSSHAuthSock || dockerutil.IsLima()) {
		return nil
	}
	conn, err := net.DialTimeout("unix", upstream, 2*time.Second)
	if opErr, ok := errors.AsType[*net.OpError](err); ok {
		return opErr.Err
	}
	if err != nil {
		return err
	}
	return conn.Close()
}

// sshAgentUpstreamMount returns the bind mount that exposes the upstream socket
// under /upstream, and the socket's name there.
func sshAgentUpstreamMount(upstream string) (mount string, name string) {
	// A host agent can recreate its socket, which a file bind mount would
	// miss, so mount the directory. Provider sockets live as long as the VM,
	// and Colima's is a symlink that only a file mount resolves.
	if upstream == hostServicesSSHAuthSock {
		return upstream + ":/upstream/agent.sock", "agent.sock"
	}
	return path.Dir(upstream) + ":/upstream", path.Base(upstream) //nolint:forbidigo // socket path on the Docker host
}

var appleContainerSSHAgentWarning sync.Once

// AppleContainerSSHAgentSocket returns the host agent socket that web mounts
// directly on Apple Container, or "" when there is none. Apple Container
// relays a bind-mounted host socket into the container's VM, but nothing can
// reach a socket inside ddev-ssh-agent's VM.
func AppleContainerSSHAgentSocket() string {
	if !dockerutil.IsAppleContainer() || globalconfig.DdevGlobalConfig.SSHAgentUpstream == "" {
		return ""
	}
	sock, err := SSHAgentUpstreamSocket()
	if err != nil {
		appleContainerSSHAgentWarning.Do(func() { util.Warning("%v; web has no SSH agent", err) })
		return ""
	}
	return sock
}

// SSHAuthComposeYAMLPath returns the filepath to the base .ssh-auth-compose yaml file.
func SSHAuthComposeYAMLPath() string {
	globalDir := globalconfig.GetGlobalDdevDir()
	dest := filepath.Join(globalDir, ".ssh-auth-compose.yaml")
	return dest
}

// FullRenderedSSHAuthComposeYAMLPath returns the filepath to the rendered
// .ssh-auth-compose-full.yaml file.
func FullRenderedSSHAuthComposeYAMLPath() string {
	globalDir := globalconfig.GetGlobalDdevDir()
	dest := filepath.Join(globalDir, ".ssh-auth-compose-full.yaml")
	return dest
}

// EnsureSSHAgentContainer ensures the ssh-auth container is running.
func (app *DdevApp) EnsureSSHAgentContainer() error {
	RunUpgradeCheck()

	util.Verbose("Ensuring ddev-ssh-agent container is running with the current image")
	// An unusable upstream must not block projects from starting.
	upstream, err := SSHAgentUpstreamSocket()
	if err != nil {
		util.Warning("%v; using DDEV's own SSH agent instead", err)
	}
	// Keep relaying to a socket that isn't there yet, because the directory
	// mount lets the relay reach the agent once it starts.
	var listenErr error
	if upstream != "" {
		if listenErr = CheckSSHAgentUpstreamListening(upstream); listenErr != nil {
			util.Warning("No SSH agent is listening at %s (%v); containers can't use its keys until that agent is running", upstream, listenErr)
		}
	}
	// The lock is not reentrant, so the network has to exist before it is taken.
	dockerutil.EnsureDdevNetwork()

	// A download can be slow, so it happens before the lock is taken.
	if err := dockerutil.Pull(ddevImages.GetSSHAuthImage()); err != nil {
		return err
	}

	// Released before the wait for the container to become ready.
	unlock := dockerutil.AcquireGlobalLock("ddev-ssh-agent setup")
	defer unlock()

	sshContainer, err := findDdevSSHAuth()
	if err != nil {
		return err
	}
	// Nothing to do if the ssh container is running with the current image and upstream.
	// Use HasSuffix to handle registry prefixes (e.g. docker.io/) that Podman includes in image names.
	if sshContainer != nil &&
		strings.HasSuffix(sshContainer.Image, ddevImages.GetSSHAuthImage()) &&
		sshContainer.Labels[sshAgentUpstreamLabel] == upstream &&
		(sshContainer.State == "running" || sshContainer.State == "starting") {
		return nil
	}

	composeFile, err := app.CreateSSHAuthComposeFile()
	if err != nil {
		return err
	}

	_ = app.DockerEnv()

	downProject, loadErr := dockerutil.LoadComposeProject([]string{composeFile}, api.ProjectLoadOptions{
		ProjectName: SSHAuthName,
	})
	if loadErr != nil {
		util.Warning("failed to load compose project for %s: %v", composeFile, loadErr)
	} else {
		downCtx, downSvc, svcErr := dockerutil.NewComposeService()
		if svcErr != nil {
			util.Warning("failed to create compose service: %v", svcErr)
		} else {
			if downErr := downSvc.Down(downCtx, downProject.Name, api.DownOptions{Project: downProject, RemoveOrphans: true}); downErr != nil {
				util.Warning("failed to docker-compose down on %s: %v", composeFile, downErr)
			}
			dockerutil.CloseComposeService(downSvc)
		}
	}

	// Now restart ddev-ssh-agent
	upProject, err := dockerutil.LoadComposeProject([]string{composeFile}, api.ProjectLoadOptions{
		ProjectName: SSHAuthName,
	})
	if err != nil {
		return fmt.Errorf("failed to start ddev-ssh-agent: %v", err)
	}
	upCtx, upSvc, err := dockerutil.NewComposeService()
	if err != nil {
		return fmt.Errorf("failed to start ddev-ssh-agent: %v", err)
	}
	defer dockerutil.CloseComposeService(upSvc)
	progress := display.ModeQuiet
	if globalconfig.DdevVerbose {
		progress = display.ModePlain
	}
	err = upSvc.Up(upCtx, upProject, api.UpOptions{
		Create: api.CreateOptions{
			Build:         &api.BuildOptions{Progress: progress},
			RemoveOrphans: true,
		},
		Start: api.StartOptions{Project: upProject},
	})
	if err != nil {
		return fmt.Errorf("failed to start ddev-ssh-agent: %v", err)
	}

	unlock()

	// ensure we have a happy sshAuth
	label := map[string]string{
		"com.docker.compose.project": SSHAuthName,
		"com.docker.compose.oneoff":  "False",
	}
	sshWaitTimeout := 60
	util.Debug(`Waiting for ddev-ssh-agent to become ready, timeout=%v`, sshWaitTimeout)
	logOutput, err := dockerutil.ContainerWait(sshWaitTimeout, label)
	if err != nil {
		return fmt.Errorf("ddev-ssh-agent failed to become ready; log=%s, err=%v", logOutput, err)
	}

	if upstream != "" {
		if listenErr == nil {
			util.Success("ssh-agent container is relaying to the SSH agent at %s", upstream)
		}
	} else {
		util.Warning("ssh-agent container is running: If you want to add authentication to the ssh-agent container, run 'ddev auth ssh' to enable your keys.")
	}
	return nil
}

// RemoveSSHAgentContainer brings down the ddev-ssh-agent if it's running.
func RemoveSSHAgentContainer() error {
	defer dockerutil.AcquireGlobalLock("ddev-ssh-agent setup")()
	return removeSSHAgentContainer()
}

// removeSSHAgentContainer is RemoveSSHAgentContainer for callers that already hold the global lock.
func removeSSHAgentContainer() error {
	// Stop the container if it exists
	err := dockerutil.RemoveContainer(globalconfig.DdevSSHAgentContainer)
	if err != nil {
		if ok := dockerutil.IsErrNotFound(err); !ok {
			return err
		}
	}
	if globalconfig.DdevGlobalConfig.SSHAgentUpstream == "" {
		util.Warning("The ddev-ssh-agent container has been removed. When you start it again you will have to use 'ddev auth ssh' to provide key authentication again.")
	}
	return nil
}

// CreateSSHAuthComposeFile creates the docker-compose file for the ddev-ssh-agent
func (app *DdevApp) CreateSSHAuthComposeFile() (string, error) {
	var doc bytes.Buffer
	f, ferr := os.Create(SSHAuthComposeYAMLPath())
	if ferr != nil {
		return "", ferr
	}
	defer util.CheckClose(f)

	uid, gid, _ := dockerutil.GetContainerUser()
	timezone, _ := util.GetLocalTimezone()

	_ = app.DockerEnv()

	upstream, _ := SSHAgentUpstreamSocket()
	templateVars := map[string]any{
		"SSHAuthImage":   ddevImages.GetSSHAuthImage(),
		"UID":            uid,
		"GID":            gid,
		"Timezone":       timezone,
		"UseKeepID":      dockerutil.UseKeepID(),
		"UpstreamLabel":  sshAgentUpstreamLabel,
		"UpstreamSocket": upstream,
	}
	if upstream != "" {
		templateVars["UpstreamMount"], templateVars["UpstreamName"] = sshAgentUpstreamMount(upstream)
	}
	t, err := template.New("ssh_auth_compose_template.yaml").Funcs(getTemplateFuncMap()).ParseFS(bundledAssets, "ssh_auth_compose_template.yaml")
	if err != nil {
		return "", err
	}
	err = t.Execute(&doc, templateVars)
	util.CheckErr(err)
	_, err = f.WriteString(doc.String())
	util.CheckErr(err)

	fullHandle, err := os.Create(FullRenderedSSHAuthComposeYAMLPath())
	if err != nil {
		return "", err
	}

	userFiles, err := filepath.Glob(filepath.Join(globalconfig.GetGlobalDdevDir(), "ssh-auth-compose.*.yaml"))
	if err != nil {
		return "", err
	}
	files := append([]string{SSHAuthComposeYAMLPath()}, userFiles...)
	project, err := dockerutil.LoadComposeProject(files, api.ProjectLoadOptions{
		ProjectName: SSHAuthName,
	})
	if err != nil {
		return "", err
	}
	if err = project.CheckContainerNameUnicity(); err != nil {
		return "", err
	}
	injectDdevLabels(project, nil)
	setDefaultUmask(project)
	fullContentsBytes, err := project.MarshalYAML()
	if err != nil {
		return "", err
	}
	fullContentsBytes = util.EscapeDollarSign(fullContentsBytes)
	_, err = fullHandle.Write(fullContentsBytes)
	if err != nil {
		return "", err
	}
	return FullRenderedSSHAuthComposeYAMLPath(), nil
}

// findDdevSSHAuth uses FindContainerByLabels to get our sshAuth container and
// return it (or nil if it doesn't exist yet)
func findDdevSSHAuth() (*container.Summary, error) {
	containerQuery := map[string]string{
		"com.docker.compose.project": SSHAuthName,
		"com.docker.compose.oneoff":  "False",
	}

	c, err := dockerutil.FindContainerByLabels(containerQuery)
	if err != nil {
		return nil, fmt.Errorf("failed to execute findContainersByLabels, %v", err)
	}
	return c, nil
}

// RenderSSHAuthStatus returns a user-friendly string showing sshAuth-status
func RenderSSHAuthStatus() string {
	status, _ := GetSSHAuthStatus()
	var renderedStatus string

	switch status {
	case "healthy":
		renderedStatus = util.ColorizeText(status, "green")
	case "exited":
		fallthrough
	default:
		renderedStatus = util.ColorizeText(status, "red")
	}
	return fmt.Sprintf("\nssh-auth status: %v", renderedStatus)
}

// GetSSHAuthStatus returns the ssh-agent container health and its latest
// healthcheck log, or stopped if the container isn't found, like
// GetRouterStatus().
func GetSSHAuthStatus() (string, string) {
	label := map[string]string{
		"com.docker.compose.project": SSHAuthName,
		"com.docker.compose.oneoff":  "False",
	}
	c, err := dockerutil.FindContainerByLabels(label)
	if err != nil || c == nil {
		return SiteStopped, ""
	}
	return dockerutil.GetContainerHealth(c)
}
