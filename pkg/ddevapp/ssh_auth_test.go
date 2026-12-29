package ddevapp_test

import (
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ddev/ddev/cmd/ddev/cmd"
	"github.com/ddev/ddev/pkg/ddevapp"
	ddevImages "github.com/ddev/ddev/pkg/docker"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/testcommon"
	"github.com/ddev/ddev/pkg/util"
	asrt "github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSSHAuth tests basic SSH authentication
func TestSSHAuth(t *testing.T) {
	if dockerutil.IsAppleContainer() {
		t.Skip("Skipping: ddev-ssh-agent doesn't run on Apple Container; TestAppleContainerSSHAgent covers its replacement")
	}
	testcommon.SkipIfNoBindMountsTest(t, "ddev auth ssh bind-mounts the keys, see https://github.com/ddev/ddev/issues/7815")
	if dockerutil.IsColima() {
		t.Skip("Skipping on Colima")
	}
	assert := asrt.New(t)
	origDir, _ := os.Getwd()
	// A global config without ssh_agent_upstream, because this test changes the keys in the agent
	tmpXdgConfigHomeDir := testcommon.CopyGlobalDdevDir(t)
	t.Cleanup(func() { testcommon.ResetGlobalDdevDir(t, tmpXdgConfigHomeDir) })
	app := &ddevapp.DdevApp{}

	runTime := util.TimeTrackC(t.Name())

	//  Add a docker-compose service that has SSH server and mounted authorized_keys
	site := TestSites[0]
	// If running this with GOTEST_SHORT we have to create the directory, tarball etc.
	if site.Dir == "" || !fileutil.FileExists(site.Dir) {
		err := site.Prepare()
		if err != nil {
			t.Fatalf("Prepare() failed on TestSite.Prepare() site=%s, err=%v", site.Name, err)
		}
	}

	testcommon.ClearDockerEnv()

	err := app.Init(site.Dir)
	require.NoError(t, err, "app.Init() failed on site %s in dir %s, err=%v", site.Name, site.Dir, err)
	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.Chdir(origDir)
		assert.NoError(err)
		_ = os.RemoveAll(app.GetConfigPath(".ssh"))
		_ = os.RemoveAll(app.GetConfigPath("docker-compose.sshserver.yaml"))
	})
	srcDdev := filepath.Join(origDir, "testdata", t.Name(), ".ddev")
	err = fileutil.CopyDir(filepath.Join(srcDdev, ".ssh"), app.GetConfigPath(".ssh"))
	require.NoError(t, err)
	err = util.Chmod(app.GetConfigPath(".ssh"), 0700)
	require.NoError(t, err)
	err = util.Chmod(app.GetConfigPath(".ssh/authorized_keys"), 0600)
	require.NoError(t, err)
	err = util.Chmod(app.GetConfigPath(".ssh/id_rsa"), 0600)
	require.NoError(t, err)
	err = fileutil.CopyFile(filepath.Join(srcDdev, "docker-compose.sshserver.yaml"), app.GetConfigPath("docker-compose.sshserver.yaml"))
	require.NoError(t, err)

	// Start with the testsite stopped (and everything stopped)
	err = app.Stop(true, false)
	assert.NoError(err)

	// Make absolutely sure the ssh-agent is created from scratch.
	err = ddevapp.RemoveSSHAgentContainer()
	require.NoError(t, err)

	err = app.Start()
	require.NoError(t, err)

	err = app.EnsureSSHAgentContainer()
	require.NoError(t, err)

	// Try a simple ssh (with no auth set up), it should fail with "Permission denied"
	_, stderr, err := app.Exec(&ddevapp.ExecOpts{
		Service: "web",
		Cmd:     "rm -f /home/.ssh-agent/known_hosts; ssh -o BatchMode=yes root@test-ssh-server pwd",
	})

	assert.Error(err)
	assert.Contains(stderr, "Permission denied")

	// Add the passphrase-protected key the same way `ddev auth ssh` does, driving the
	// prompt with expect. The key is added by explicit path because bare `ssh-add` would
	// abort with "No user found with uid" - the host user has no account in the image.
	expectScript := `
set timeout 10
spawn ssh-add id_rsa
expect {
    "Enter passphrase" { send "testkey\n" }
    eof { puts "FAIL: ssh-add exited before prompting for a passphrase"; exit 2 }
    timeout { puts "FAIL: timed out waiting for passphrase prompt"; exit 2 }
}
expect {
    "Identity added" {}
    eof { puts "FAIL: ssh-add exited without adding the key"; exit 3 }
    timeout { puts "FAIL: timed out waiting for the key to be added"; exit 3 }
}
expect eof
`
	expectCmd := "expect -c '" + expectScript + "'"
	uid, gid, _ := dockerutil.GetContainerUser()
	if dockerutil.IsDockerRootless() {
		uid, gid = "0", "0"
	}
	sshKeyPath := app.GetConfigPath(".ssh")

	// No `-t`: expect drives the passphrase prompt over its own pty, so we don't need
	// a TTY on the container and can capture the output to assert on it.
	args := []string{"run", "--rm", "--volumes-from=" + ddevapp.SSHAuthName, "-v", sshKeyPath + ":/tmp/sshtmp", "-u", uid + ":" + gid}
	containerCmd := "docker"
	if dockerutil.IsPodmanRootless() {
		containerCmd = "podman"
	}
	// keep-id is only correct on Linux Podman rootless; on macOS the VM's
	// subuid/subgid range cannot map host GIDs so keep-id must not be used.
	// Using it here would mismatch the userns of the ddev-ssh-agent container
	// (which also omits keep-id on macOS), causing "Permission denied" on the socket.
	if dockerutil.UseKeepID() {
		args = append(args, "--userns=keep-id")
	}
	args = append(args, "--entrypoint", "bash", ddevImages.GetSSHAuthImage(), "-c", cmd.GetAuthSSHCmd(expectCmd))

	out, err := exec.RunHostCommand(containerCmd, args...)
	require.NoError(t, err, "ssh-add via expect failed; output:\n%s", out)
	require.Contains(t, out, "Identity added", "ssh-add did not report success; output:\n%s", out)

	// Try SSH, should succeed
	stdout, _, err := app.Exec(&ddevapp.ExecOpts{
		Service: "web",
		Cmd:     "rm -f /home/.ssh-agent/known_hosts; ssh root@test-ssh-server pwd",
	})
	stdout = strings.Trim(stdout, "\r\n")
	assert.Equal("/root", stdout)
	assert.NoError(err)

	err = app.Stop(true, false)
	assert.NoError(err)

	// Now start it up again; we shouldn't need to add the key this time
	err = app.Start()
	require.NoError(t, err)

	// Try SSH, should succeed
	stdout, _, err = app.Exec(&ddevapp.ExecOpts{
		Service: "web",
		Cmd:     "rm -f /home/.ssh-agent/known_hosts; ssh root@test-ssh-server pwd",
	})
	stdout = strings.Trim(stdout, "\r\n")
	assert.Equal("/root", stdout)
	assert.NoError(err)

	err = app.Stop(true, false)
	assert.NoError(err)

	runTime()
}

// TestSshAuthConfigOverride tests that the ~/.ddev/.ssh-auth-compose-compose.yaml can be overridden
// with ~/.ddev/ssh-auth-compose.*.yaml
func TestSshAuthConfigOverride(t *testing.T) {
	if dockerutil.IsAppleContainer() {
		t.Skip("Skipping: ddev-ssh-agent doesn't run on Apple Container; TestAppleContainerSSHAgent covers its replacement")
	}
	assert := asrt.New(t)
	pwd, _ := os.Getwd()
	testDir := testcommon.CreateTmpDir(t.Name())
	_ = os.Chdir(testDir)
	overrideYaml := filepath.Join(globalconfig.GetGlobalDdevDir(), "ssh-auth-compose.override.yaml")

	// Remove the ddev-ssh-agent, since the start code checks to see if it's
	// running and doesn't restart it if it's running
	_ = dockerutil.RemoveContainer("ddev-ssh-agent")

	testcommon.ClearDockerEnv()

	app, err := ddevapp.NewApp(testDir, true)
	assert.NoError(err)
	err = app.WriteConfig()
	assert.NoError(err)
	err = fileutil.CopyFile(filepath.Join(pwd, "testdata", t.Name(), "ssh-auth-compose.override.yaml"), overrideYaml)
	assert.NoError(err)

	answer := fileutil.RandomFilenameBase()
	t.Setenv("ANSWER", answer)
	assert.NoError(err)
	assert.NoError(err)
	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		err = os.Chdir(pwd)
		assert.NoError(err)
		_ = os.RemoveAll(testDir)
		_ = os.Remove(overrideYaml)
	})

	err = app.Start()
	assert.NoError(err)

	stdout, _, err := dockerutil.Exec("ddev-ssh-agent", "bash -c 'echo $ANSWER'", "")
	assert.Equal(answer+"\n", stdout)
}

// TestSSHAgentUpstream checks that ssh_agent_upstream turns ddev-ssh-agent
// into a relay to an existing agent, and that clearing it restores the default.
func TestSSHAgentUpstream(t *testing.T) {
	if dockerutil.IsAppleContainer() {
		t.Skip("Skipping: ddev-ssh-agent doesn't run on Apple Container; TestAppleContainerSSHAgent covers its replacement")
	}
	testcommon.SkipIfNoBindMountsTest(t, "the SSH agent relays a host socket")
	origUpstream := globalconfig.DdevGlobalConfig.SSHAgentUpstream
	// Code under test can write the global config, so restore the file too.
	t.Cleanup(func() {
		globalconfig.DdevGlobalConfig.SSHAgentUpstream = origUpstream
		_ = globalconfig.WriteGlobalConfig(globalconfig.DdevGlobalConfig)
		_ = dockerutil.RemoveContainer(ddevapp.SSHAuthName)
	})
	app := &ddevapp.DdevApp{}

	globalconfig.DdevGlobalConfig.SSHAgentUpstream = "relative/agent.sock"
	_, err := ddevapp.SSHAgentUpstreamSocket()
	require.Error(t, err)
	_ = dockerutil.RemoveContainer(ddevapp.SSHAuthName)
	err = app.EnsureSSHAgentContainer()
	require.NoError(t, err)
	stdout, _, err := dockerutil.Exec(ddevapp.SSHAuthName, "killall -0 ssh-agent", "")
	require.NoError(t, err, stdout)

	// Windows refuses every upstream, so the project must still start with
	// DDEV's own agent rather than a relay.
	if nodeps.IsWindows() {
		for _, value := range []string{"host", `C:\Users\me\agent.sock`} {
			globalconfig.DdevGlobalConfig.SSHAgentUpstream = value
			_, err = ddevapp.SSHAgentUpstreamSocket()
			require.ErrorContains(t, err, "doesn't work on Windows", value)
			require.NoError(t, app.EnsureSSHAgentContainer(), value)
			stdout, _, err = dockerutil.Exec(ddevapp.SSHAuthName, "killall -0 ssh-agent", "")
			require.NoError(t, err, stdout)
		}
		return
	}

	upstreamDir := testcommon.CreateTmpDir(t.Name())
	t.Cleanup(func() {
		_ = os.RemoveAll(upstreamDir)
	})
	upstreamSock := filepath.Join(upstreamDir, "agent.sock")
	globalconfig.DdevGlobalConfig.SSHAgentUpstream = upstreamSock
	sock, err := ddevapp.SSHAgentUpstreamSocket()
	require.NoError(t, err)
	require.Equal(t, upstreamSock, sock)

	_, err = app.CreateSSHAuthComposeFile()
	require.NoError(t, err)
	rendered, err := fileutil.ReadFileIntoString(ddevapp.SSHAuthComposeYAMLPath())
	require.NoError(t, err)
	require.Contains(t, rendered, upstreamDir+":/upstream")
	require.Contains(t, rendered, "UNIX-CONNECT:/upstream/agent.sock")
	require.Contains(t, rendered, "killall -0 socat")

	// A socket in a host directory reaches containers only when Docker runs
	// on the host itself, or is Docker Desktop mounting from a WSL2 distro,
	// not through a macOS VM file share.
	sshAgentPath, lookErr := osexec.LookPath("ssh-agent")
	if !nodeps.IsLinux() || (dockerutil.IsDockerDesktop() && !nodeps.IsWSL2()) || lookErr != nil {
		t.Log("Skipping live relay check: needs Linux with native Docker and ssh-agent")
		return
	}
	keyFile := filepath.Join(upstreamDir, "id_ed25519")
	out, err := exec.RunHostCommand("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "ddev-upstream-test", "-f", keyFile)
	require.NoError(t, err, out)
	// Beside ssh-agent, because WSL2 users may put Windows ssh-add.exe first on PATH.
	sshAddPath := filepath.Join(filepath.Dir(sshAgentPath), "ssh-add")
	startAgent := func() {
		_ = os.Remove(upstreamSock)
		out, err := exec.RunHostCommand(sshAgentPath, "-a", upstreamSock)
		require.NoError(t, err, out)
		out, err = exec.RunHostCommand("bash", "-c", "SSH_AUTH_SOCK="+upstreamSock+" "+sshAddPath+" "+keyFile)
		require.NoError(t, err, out)
	}
	stopAgent := func() {
		_, _ = exec.RunHostCommand("pkill", "-f", "ssh-agent -a "+upstreamSock)
	}
	t.Cleanup(stopAgent)
	startAgent()

	err = app.EnsureSSHAgentContainer()
	require.NoError(t, err)
	stdout, stderr, err := dockerutil.Exec(ddevapp.SSHAuthName, "ssh-add -l", "")
	require.NoError(t, err, stderr)
	require.Contains(t, stdout, "ddev-upstream-test")
	relay, err := dockerutil.FindContainerByName(ddevapp.SSHAuthName)
	require.NoError(t, err)
	require.NotNil(t, relay)

	// The relay mounts the socket's directory, so a restarted agent is picked
	// up without recreating ddev-ssh-agent.
	stopAgent()
	require.Eventually(t, func() bool {
		_, _, err := dockerutil.Exec(ddevapp.SSHAuthName, "ssh-add -l", "")
		return err != nil
	}, 10*time.Second, 500*time.Millisecond)
	startAgent()
	stdout, stderr, err = dockerutil.Exec(ddevapp.SSHAuthName, "ssh-add -l", "")
	require.NoError(t, err, stderr)
	require.Contains(t, stdout, "ddev-upstream-test")
	restarted, err := dockerutil.FindContainerByName(ddevapp.SSHAuthName)
	require.NoError(t, err)
	require.Equal(t, relay.ID, restarted.ID)

	// VS Code Remote sets SSH_AUTH_SOCK to a symlink in another directory.
	linkDir := testcommon.CreateTmpDir(t.Name() + "-link")
	t.Cleanup(func() {
		_ = os.RemoveAll(linkDir)
	})
	link := filepath.Join(linkDir, "vscode-ssh-auth-sock")
	require.NoError(t, os.Symlink(upstreamSock, link))
	globalconfig.DdevGlobalConfig.SSHAgentUpstream = "host"
	t.Setenv("SSH_AUTH_SOCK", link)
	sock, err = ddevapp.SSHAgentUpstreamSocket()
	require.NoError(t, err)
	require.Equal(t, upstreamSock, sock)
	err = app.EnsureSSHAgentContainer()
	require.NoError(t, err)
	stdout, stderr, err = dockerutil.Exec(ddevapp.SSHAuthName, "ssh-add -l", "")
	require.NoError(t, err, stderr)
	require.Contains(t, stdout, "ddev-upstream-test")

	globalconfig.DdevGlobalConfig.SSHAgentUpstream = ""
	err = app.EnsureSSHAgentContainer()
	require.NoError(t, err)
	stdout, _, _ = dockerutil.Exec(ddevapp.SSHAuthName, "ssh-add -l", "")
	require.NotContains(t, stdout, "ddev-upstream-test")
}

// TestSSHAgentUpstreamHost checks ssh_agent_upstream=host against the macOS
// agent that Docker providers forward, and the fallback where none is forwarded.
func TestSSHAgentUpstreamHost(t *testing.T) {
	if dockerutil.IsAppleContainer() {
		t.Skip("Skipping: ddev-ssh-agent doesn't run on Apple Container; TestAppleContainerSSHAgent covers its replacement")
	}
	if !nodeps.IsMacOS() {
		t.Skip("Skipping: macOS Docker providers only")
	}
	var err error
	if !dockerutil.IsOrbStack() {
		hostSock := os.Getenv("SSH_AUTH_SOCK")
		if out, err := exec.RunHostCommand("ssh-add", "-l"); hostSock == "" || (err != nil && !strings.Contains(out, "no identities")) {
			t.Skipf("Skipping: no usable macOS SSH agent (SSH_AUTH_SOCK=%q): %s", hostSock, out)
		}
	}

	origUpstream := globalconfig.DdevGlobalConfig.SSHAgentUpstream
	// Code under test can write the global config, so restore the file too.
	t.Cleanup(func() {
		globalconfig.DdevGlobalConfig.SSHAgentUpstream = origUpstream
		_ = globalconfig.WriteGlobalConfig(globalconfig.DdevGlobalConfig)
		_ = dockerutil.RemoveContainer(ddevapp.SSHAuthName)
	})
	if !dockerutil.IsOrbStack() {
		keyDir := testcommon.CreateTmpDir(t.Name())
		keyFile := filepath.Join(keyDir, "id_ed25519")
		out, err := exec.RunHostCommand("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "ddev-upstream-host-test", "-f", keyFile)
		require.NoError(t, err, out)
		out, err = exec.RunHostCommand("ssh-add", keyFile)
		require.NoError(t, err, out)
		t.Cleanup(func() {
			_, _ = exec.RunHostCommand("ssh-add", "-d", keyFile)
			_ = os.RemoveAll(keyDir)
		})
	}

	globalconfig.DdevGlobalConfig.SSHAgentUpstream = "host"
	_ = dockerutil.RemoveContainer(ddevapp.SSHAuthName)
	_, sockErr := ddevapp.SSHAgentUpstreamSocket()
	app := &ddevapp.DdevApp{}
	err = app.EnsureSSHAgentContainer()
	require.NoError(t, err)

	// Podman, and Lima without ssh.forwardAgent, fall back to DDEV's own agent.
	if sockErr != nil {
		t.Logf("No forwarded agent, expecting fallback: %v", sockErr)
		out, _, err := dockerutil.Exec(ddevapp.SSHAuthName, "killall -0 ssh-agent", "")
		require.NoError(t, err, out)
		return
	}
	// OrbStack's host-services socket cannot receive a temporary shell-agent key.
	if dockerutil.IsOrbStack() {
		_, stderr, err := dockerutil.Exec(ddevapp.SSHAuthName, "ssh-add -l; status=$?; test $status -le 1", "")
		require.NoError(t, err, stderr)
		return
	}
	stdout, stderr, err := dockerutil.Exec(ddevapp.SSHAuthName, "ssh-add -l", "")
	if dockerutil.IsColima() && !strings.Contains(stdout, "ddev-upstream-host-test") {
		t.Skipf("Skipping: Colima was not started with --ssh-agent: %s%s", stdout, stderr)
	}
	if dockerutil.IsRancherDesktop() && !strings.Contains(stdout, "ddev-upstream-host-test") {
		t.Skipf("Skipping: Rancher Desktop doesn't set ssh.forwardAgent in override.yaml: %s%s", stdout, stderr)
	}
	require.NoError(t, err, stderr)
	require.Contains(t, stdout, "ddev-upstream-host-test")
}

// TestAppleContainerSSHAgent checks that web uses a host agent named by
// ssh_agent_upstream directly, since ddev-ssh-agent doesn't run there.
func TestAppleContainerSSHAgent(t *testing.T) {
	if !dockerutil.IsAppleContainer() {
		t.Skip("Skipping: Apple Container only")
	}
	origDir, _ := os.Getwd()
	origUpstream := globalconfig.DdevGlobalConfig.SSHAgentUpstream
	site := TestSites[0]
	if site.Dir == "" || !fileutil.FileExists(site.Dir) {
		require.NoError(t, site.Prepare())
	}
	testcommon.ClearDockerEnv()
	app := &ddevapp.DdevApp{}
	require.NoError(t, app.Init(site.Dir))

	agentDir := testcommon.CreateTmpDir(t.Name())
	sock := filepath.Join(agentDir, "agent.sock")
	agent := osexec.Command("ssh-agent", "-D", "-a", sock)
	require.NoError(t, agent.Start())
	t.Cleanup(func() {
		err := app.Stop(true, false)
		require.NoError(t, err)
		globalconfig.DdevGlobalConfig.SSHAgentUpstream = origUpstream
		_ = globalconfig.WriteGlobalConfig(globalconfig.DdevGlobalConfig)
		_ = agent.Process.Kill()
		_ = agent.Wait()
		_ = os.RemoveAll(agentDir)
		_ = os.Chdir(origDir)
	})
	require.Eventually(t, func() bool { return fileutil.FileExists(sock) }, 10*time.Second, 100*time.Millisecond)
	keyFile := filepath.Join(agentDir, "id_ed25519")
	out, err := osexec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "ddev-apple-container-test", "-f", keyFile).CombinedOutput()
	require.NoError(t, err, string(out))
	add := osexec.Command("ssh-add", keyFile)
	add.Env = append(os.Environ(), "SSH_AUTH_SOCK="+sock)
	out, err = add.CombinedOutput()
	require.NoError(t, err, string(out))

	globalconfig.DdevGlobalConfig.SSHAgentUpstream = sock
	require.NoError(t, app.Restart())

	stdout, stderr, err := app.Exec(&ddevapp.ExecOpts{Cmd: "ssh-add -l"})
	require.NoError(t, err, stderr)
	require.Contains(t, stdout, "ddev-apple-container-test")
	c, err := dockerutil.FindContainerByName(ddevapp.SSHAuthName)
	require.NoError(t, err)
	require.Nil(t, c, "ddev-ssh-agent shouldn't run on Apple Container")
}
