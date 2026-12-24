package dockerutil

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/util"
	"github.com/ddev/ddev/pkg/versionconstants"
	"github.com/docker/cli/cli-plugins/manager"
	"github.com/docker/cli/cli/command"
	"github.com/docker/cli/cli/flags"
	"github.com/docker/cli/cli/version"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/docker/compose/v5/pkg/compose"
	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/client"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// dockerManager manages Docker client configuration and connection state
// Some of these values are set on demand when first requested
type dockerManager struct {
	goContext                  context.Context            // Go context for Docker API calls
	apiClient                  client.APIClient           // Docker API for making calls to Docker daemon
	cli                        *command.DockerCli         // Docker CLI for getting dockerContextName and host
	composeForLoad             api.Compose                // compose service with io.Discard streams; used only for LoadProject - never for Up/Down/Build
	dockerContextName          string                     // Current Docker context name (e.g., "default", "desktop-linux")
	host                       string                     // Docker daemon URL (e.g., "unix:///var/run/docker.sock")
	hostIP                     string                     // IP address of Docker host
	hostIPErr                  error                      // Error from Docker host IP lookup, if any
	info                       system.Info                // Docker system information from daemon (version, OS, etc.)
	serverVersion              client.ServerVersionResult // Docker server version information
	cliPluginsMu               sync.Mutex                 // Guards cliPlugins, cliPluginsErr and cliPluginsListed
	cliPlugins                 []manager.Plugin           // CLI plugins, listed on first use
	cliPluginsErr              error                      // Error from CLI plugin discovery, if any
	cliPluginsListed           bool                       // Whether cliPlugins has been listed
	cliPluginsExtraDirsDefault []string                   // Extra directories to search for CLI plugins
}

var (
	// sDockerManager is the singleton instance of dockerManager
	sDockerManager *dockerManager
	// sDockerManagerOnce ensures sDockerManager is initialized only once
	sDockerManagerOnce sync.Once
	// sDockerManagerErr is any error encountered during sDockerManager initialization
	sDockerManagerErr error
)

// getDockerManagerInstance returns the singleton instance, initializing it if needed
func getDockerManagerInstance() (*dockerManager, error) {
	sDockerManagerOnce.Do(func() {
		sDockerManager = &dockerManager{}
		var opts *flags.ClientOptions
		// Detach stdin (an empty io.ReadCloser, not os.Stdin) so an in-process
		// compose exec doesn't compete with the bubbletea TUI for keystrokes;
		// interactive/piped execs set real stdin via SetExecStdin.
		sDockerManager.cli, opts, sDockerManagerErr = newDockerCli(io.NopCloser(bytes.NewReader(nil)))
		if sDockerManagerErr != nil {
			return
		}
		sDockerManager.cliPluginsExtraDirsDefault = sDockerManager.cli.ConfigFile().CLIPluginsExtraDirs
		// Must be done after Initialize(), which reloads configFile from disk.
		sDockerManager.updateCLIPluginsExtraDirs()
		sDockerManager.dockerContextName = sDockerManager.cli.CurrentContext()
		sDockerManager.host = sDockerManager.cli.DockerEndpoint().Host
		util.Verbose("getDockerManagerInstance(): dockerContextName=%s, host=%s", sDockerManager.dockerContextName, sDockerManager.host)
		sDockerManager.hostIP, sDockerManager.hostIPErr = getDockerIPFromDockerHost(sDockerManager.host)
		sDockerManager.goContext = context.Background()
		// We can't use sDockerManager.cli.Client(), see https://github.com/docker/cli/issues/4489
		// That's why we create a new client from flags to catch errors
		sDockerManager.apiClient, sDockerManagerErr = command.NewAPIClientFromFlags(
			opts,
			sDockerManager.cli.ConfigFile(),
		)
		if sDockerManagerErr != nil {
			return
		}
		// Inject the same client into the CLI so the compose SDK shares one HTTP transport.
		sDockerManagerErr = command.WithAPIClient(sDockerManager.apiClient)(sDockerManager.cli)
		if sDockerManagerErr != nil {
			return
		}
		// Cache a compose service with io.Discard streams, used only for LoadProject.
		// Must not be used for Up/Down/Build/Exec — those need stream/progress overrides via NewComposeService.
		// Ordering invariant: getDockerManagerInstance must run after globalconfig.EnsureGlobalConfig().
		sDockerManager.composeForLoad, sDockerManagerErr = compose.NewComposeService(
			sDockerManager.cli,
			compose.WithOutputStream(io.Discard),
			compose.WithErrorStream(io.Discard),
		)
		if sDockerManagerErr != nil {
			return
		}
		sDockerManager.serverVersion, sDockerManager.info, sDockerManagerErr = fetchServerVersionAndInfo(
			sDockerManager.goContext,
			sDockerManager.apiClient,
			sDockerManager.host,
		)
	})
	return sDockerManager, sDockerManagerErr
}

func fetchServerVersionAndInfo(ctx context.Context, apiClient client.APIClient, host string) (client.ServerVersionResult, system.Info, error) {
	// Connection-helper hosts (ssh://) spawn a separate SSH process per
	// concurrent HTTP connection, so keep startup requests sequential there.
	if strings.HasPrefix(host, "ssh://") {
		return fetchServerVersionAndInfoSequential(ctx, apiClient)
	}

	// Negotiate once before concurrent calls so ServerVersion and Info don't
	// each send HEAD /_ping; fall back to sequential calls if /_ping is rejected.
	if os.Getenv(client.EnvOverrideAPIVersion) == "" {
		if _, err := apiClient.Ping(ctx, client.PingOptions{NegotiateAPIVersion: true}); err != nil {
			// Context errors (including dial timeouts) are not marked as failed connections.
			if client.IsErrConnectionFailed(err) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				return client.ServerVersionResult{}, system.Info{}, err
			}
			return fetchServerVersionAndInfoSequential(ctx, apiClient)
		}
	}

	infoCtx, cancelInfo := context.WithCancel(ctx)
	defer cancelInfo()

	var (
		wg      sync.WaitGroup
		infoRes client.SystemInfoResult
		infoErr error
	)
	wg.Go(func() {
		infoRes, infoErr = apiClient.Info(infoCtx, client.InfoOptions{})
	})

	versionRes, versionErr := apiClient.ServerVersion(ctx, client.ServerVersionOptions{})
	if versionErr != nil {
		cancelInfo()
		wg.Wait()
		return client.ServerVersionResult{}, system.Info{}, versionErr
	}

	wg.Wait()
	if infoErr != nil {
		return client.ServerVersionResult{}, system.Info{}, infoErr
	}
	return versionRes, infoRes.Info, nil
}

func fetchServerVersionAndInfoSequential(ctx context.Context, apiClient client.APIClient) (client.ServerVersionResult, system.Info, error) {
	versionRes, err := apiClient.ServerVersion(ctx, client.ServerVersionOptions{})
	if err != nil {
		return client.ServerVersionResult{}, system.Info{}, err
	}
	infoRes, err := apiClient.Info(ctx, client.InfoOptions{})
	if err != nil {
		return client.ServerVersionResult{}, system.Info{}, err
	}
	return versionRes, infoRes.Info, nil
}

// newDockerCli returns an initialized Docker CLI that reads in and discards
// docker/cli's own output, such as config file warnings, along with the
// client options it was initialized with.
func newDockerCli(in io.ReadCloser) (*command.DockerCli, *flags.ClientOptions, error) {
	// Set the Docker CLI version for User-Agent header
	version.Version = "ddev-" + versionconstants.DdevVersion
	dockerCli, err := command.NewDockerCli(command.WithCombinedStreams(io.Discard), command.WithInputStream(in))
	if err != nil {
		return nil, nil, err
	}
	// InstallFlags and SetDefaultOptions are necessary to match
	// the plugin mode behavior to handle env vars such as
	// DOCKER_TLS and DOCKER_TLS_VERIFY.
	// See https://github.com/docker/cli/blob/master/cmd/docker-trust/trust/commands.go
	flagSet := pflag.NewFlagSet("ddev", pflag.ContinueOnError)
	opts := flags.NewClientOptions()
	opts.InstallFlags(flagSet)
	opts.SetDefaultOptions(flagSet)
	return dockerCli, opts, dockerCli.Initialize(opts)
}

// GetDockerClient returns the Go context and the Docker API client
func GetDockerClient() (context.Context, client.APIClient, error) {
	dm, err := getDockerManagerInstance()
	if err != nil {
		return nil, nil, err
	}
	return dm.goContext, dm.apiClient, nil
}

// GetDockerClientInfo returns the Docker system information from the daemon
func GetDockerClientInfo() (system.Info, error) {
	dm, err := getDockerManagerInstance()
	if err != nil {
		return system.Info{}, err
	}
	return dm.info, nil
}

// GetDockerContextNameAndHost returns the Docker context name and host.
// They are resolved before connecting, so they are returned along with
// any error from reaching the Docker daemon.
func GetDockerContextNameAndHost() (string, string, error) {
	dm, err := getDockerManagerInstance()
	return dm.dockerContextName, dm.host, err
}

// GetDockerIP returns either the default Docker IP address (127.0.0.1)
// or the value as configured by Docker host (if it is a tcp:// URL)
func GetDockerIP() (string, error) {
	dm, err := getDockerManagerInstance()
	if err != nil {
		return "", err
	}
	return dm.hostIP, dm.hostIPErr
}

// IsRemoteDockerHost returns true if the Docker host IP is not a local address,
// indicating that Docker is running on a remote machine.
func IsRemoteDockerHost() bool {
	dockerIP, err := GetDockerIP()
	if err != nil {
		return false
	}
	parsedIP := net.ParseIP(dockerIP)
	if parsedIP == nil || parsedIP.IsLoopback() {
		return false
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return true // If we can't determine local IPs, assume remote to be safe
	}
	for _, addr := range addrs {
		if ipNet, ok := addr.(*net.IPNet); ok && ipNet.IP.Equal(parsedIP) {
			return false
		}
	}
	return true
}

// getDockerIPFromDockerHost returns the IP address of the Docker host based on the provided Docker host string.
func getDockerIPFromDockerHost(host string) (string, error) {
	// Default to localhost
	hostIP := "127.0.0.1"
	dockerHostURL, err := url.Parse(host)
	if err != nil {
		return hostIP, fmt.Errorf("failed to parse host=%s: %v", host, err)
	}
	hostPart := dockerHostURL.Hostname()
	if hostPart == "" {
		return hostIP, nil
	}
	// Check to see if the hostname we found is an IP address
	addr := net.ParseIP(hostPart)
	if addr == nil {
		// If it wasn't an IP address, look it up to get IP address
		ip, err := net.DefaultResolver.LookupIP(context.Background(), "ip4", hostPart)
		if err == nil && len(ip) > 0 {
			hostPart = ip[0].String()
		} else {
			return hostIP, fmt.Errorf("failed to look up IP address for host=%s, hostname=%s: %v", host, hostPart, err)
		}
	}
	hostIP = hostPart
	return hostIP, nil
}

// RetryAfterError lets the next Docker call connect again if the last
// attempt failed, for example because Docker was not running yet. It is
// not thread-safe.
func RetryAfterError() {
	if sDockerManagerErr != nil {
		sDockerManager, sDockerManagerErr, sDockerManagerOnce = nil, nil, sync.Once{}
	}
}

// ResetDockerHost resets cached Docker host data in singleton (it's not thread-safe).
// Used for testing only.
func ResetDockerHost(host string) error {
	dm, err := getDockerManagerInstance()
	if err != nil {
		return err
	}
	dm.host = host
	dm.hostIP, dm.hostIPErr = getDockerIPFromDockerHost(dm.host)
	return nil
}

// updateCLIPluginsExtraDirs updates CLIPluginsExtraDirs by prepending any
// platform-specific plugin directories ahead of the saved defaults.
// DDEV's global bin dir takes highest priority (prepended last), so its
// buildx overrides both the snap path and any user-configured dirs.
func (dm *dockerManager) updateCLIPluginsExtraDirs() {
	dirs := dm.cliPluginsExtraDirsDefault
	if nodeps.IsLinux() {
		// Respect docker-buildx bundled with Docker snap on Linux https://snapcraft.io/docker
		if dockerPath, err := exec.LookPath("docker"); err == nil && dockerPath == "/snap/bin/docker" {
			dirs = append([]string{"/snap/docker/current/usr/libexec/docker/cli-plugins"}, dirs...)
		}
	}
	if globalconfig.GetRequiredDockerBuildxVersion() != "" {
		// Prepend global ddev bin directory so it takes priority over snap and
		// any user-configured extra dirs and ~/.docker/cli-plugins.
		dirs = append([]string{filepath.Join(globalconfig.GetGlobalDdevDir(), "bin")}, dirs...)
	}
	dm.cli.ConfigFile().CLIPluginsExtraDirs = dirs
}

// ResetCLIPlugins resets the cached list of Docker CLI plugins in the singleton.
func ResetCLIPlugins() error {
	dm, err := getDockerManagerInstance()
	if err != nil {
		return err
	}
	dm.cliPluginsMu.Lock()
	dm.updateCLIPluginsExtraDirs()
	dm.cliPluginsListed = false
	dm.cliPluginsMu.Unlock()
	_, err = dm.listCLIPlugins()
	return err
}

// listCLIPlugins lists the CLI plugins once. Listing runs every plugin,
// which can take seconds the first time each runs, for example on Windows,
// so it is left out of connecting to Docker.
func (dm *dockerManager) listCLIPlugins() ([]manager.Plugin, error) {
	dm.cliPluginsMu.Lock()
	defer dm.cliPluginsMu.Unlock()
	if !dm.cliPluginsListed && dm.cli != nil {
		dm.cliPlugins, dm.cliPluginsErr = manager.ListPlugins(dm.cli, &cobra.Command{})
		dm.cliPluginsListed = true
	}
	return dm.cliPlugins, dm.cliPluginsErr
}

// GetServerVersion gets the cached versions of Docker provider engine
// This is a struct which has all info from "docker version" command
func GetServerVersion() (client.ServerVersionResult, error) {
	dm, err := getDockerManagerInstance()
	if err != nil {
		return client.ServerVersionResult{}, err
	}
	return dm.serverVersion, nil
}

// GetDockerVersion gets the cached version of Docker provider engine
func GetDockerVersion() (string, error) {
	dm, err := getDockerManagerInstance()
	if err != nil {
		return "", err
	}
	return dm.serverVersion.Version, nil
}

// GetDockerAPIVersion gets the cached API version of Docker provider engine
// See https://docs.docker.com/engine/api/#api-version-matrix
func GetDockerAPIVersion() (string, error) {
	dm, err := getDockerManagerInstance()
	if err != nil {
		return "", err
	}
	return dm.serverVersion.APIVersion, nil
}

// GetCLIPlugins returns the list of Docker CLI plugins installed on the system.
// Results are cached after the first call. Listing them needs no daemon,
// so they are returned even when the Docker daemon can't be reached.
func GetCLIPlugins() ([]manager.Plugin, error) {
	dm, err := getDockerManagerInstance()
	plugins, pluginsErr := dm.listCLIPlugins()
	if plugins == nil {
		return nil, cmp.Or(pluginsErr, err)
	}
	return plugins, pluginsErr
}

// GetCLIPlugin returns the specified Docker CLI plugin by name, or an error if not found or if the plugin has an error.
func GetCLIPlugin(name string) (manager.Plugin, error) {
	plugins, err := GetCLIPlugins()
	if err != nil {
		return manager.Plugin{}, err
	}
	for _, p := range plugins {
		if p.Name == name {
			if p.Err != nil {
				return p, fmt.Errorf("plugin %q has error: %v", name, p.Err)
			}
			return p, nil
		}
	}
	return manager.Plugin{}, fmt.Errorf("docker CLI plugin %q not found", name)
}

// RunCLIPluginCommand runs a Docker CLI plugin command with the specified arguments and optional stdin.
// If stdin is not nil, it will be passed to the command's stdin.
// Returns the combined stdout and stderr output, and any error.
func RunCLIPluginCommand(pluginName string, stdin io.Reader, args ...string) (string, error) {
	dm, err := getDockerManagerInstance()
	if err != nil {
		return "", err
	}

	// Verify plugin exists
	_, err = GetCLIPlugin(pluginName)
	if err != nil {
		return "", err
	}

	// Create a minimal cobra command for manager.PluginRunCommand
	// It needs this to check for command conflicts
	rootCmd := &cobra.Command{}

	// Build the command arguments: docker <plugin> <args...>
	// manager.PluginRunCommand expects os.Args to be set, but we can create a command directly
	cmd, err := manager.PluginRunCommand(dm.cli, pluginName, rootCmd)
	if err != nil {
		return "", fmt.Errorf("failed to create plugin command for %q: %w", pluginName, err)
	}

	// Override the args if provided
	if len(args) > 0 {
		cmd.Args = append([]string{cmd.Path, pluginName}, args...)
	}

	// manager.PluginRunCommand sets Stdout/Stderr to os.Stdout/os.Stderr
	// We need to override them to capture output
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf

	// Set stdin if provided
	if stdin != nil {
		cmd.Stdin = stdin
	}

	err = cmd.Run()
	output := outBuf.String() + errBuf.String()
	return output, err
}
