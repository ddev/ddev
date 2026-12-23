package ddevapp

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	composeTypes "github.com/compose-spec/compose-go/v2/types"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/output"
	"github.com/ddev/ddev/pkg/util"
	"github.com/docker/compose/v5/pkg/api"
)

// WriteDockerComposeYAML writes a .ddev-docker-compose-base.yaml and related to the .ddev directory.
// It then uses `docker-compose convert` to get a canonical version of the full compose file.
// It then makes a couple of fixups to the canonical version (networks and approot bind points) by
// marshaling the canonical version to YAML and then unmarshaling it back into a canonical version.
func (app *DdevApp) WriteDockerComposeYAML() error {
	var err error

	// Create a host working_dir for the web service beforehand.
	// Otherwise, Docker will create it as root user (when Mutagen is disabled).
	// This problem (particularly for Docker volumes) is described in
	// https://github.com/moby/moby/issues/2259
	hostWorkingDir := app.GetHostWorkingDir("web", "")
	if hostWorkingDir != "" {
		_ = os.MkdirAll(hostWorkingDir, 0755)
	}

	rendered, err := app.RenderComposeYAML()
	if err != nil {
		return err
	}

	baseYAMLPath := app.DockerComposeYAMLPath()
	baseContentBytes := []byte(rendered)

	// If the file already exists and has the same content, don't overwrite it.
	skipBaseWrite := false
	if existingContent, err := os.ReadFile(baseYAMLPath); err == nil {
		if bytes.Equal(baseContentBytes, existingContent) {
			skipBaseWrite = true
		}
	}

	if !skipBaseWrite {
		f, err := os.Create(baseYAMLPath)
		if err != nil {
			return err
		}
		defer util.CheckClose(f)

		_, err = f.Write(baseContentBytes)
		if err != nil {
			return err
		}
	}

	files, err := app.ComposeFiles()
	if err != nil {
		return err
	}
	envFiles, err := app.EnvFiles()
	if err != nil {
		return err
	}
	project, err := dockerutil.LoadComposeProject(files, api.ProjectLoadOptions{
		ProjectName: app.GetComposeProjectName(),
		Profiles:    []string{`*`},
		EnvFiles:    envFiles,
	})
	if err != nil {
		return err
	}
	if err = project.CheckContainerNameUnicity(); err != nil {
		return err
	}

	app.ComposeYaml, err = fixupComposeYaml(project, app)
	if err != nil {
		return err
	}
	fullContentsBytes, err := app.ComposeYaml.MarshalYAML()
	if err != nil {
		return err
	}
	fullContentsBytes = util.EscapeDollarSign(fullContentsBytes)
	fullPath := app.DockerComposeFullRenderedYAMLPath()

	// If the file already exists and has the same content, don't overwrite it.
	skipFullWrite := false
	if existingContent, err := os.ReadFile(fullPath); err == nil {
		if bytes.Equal(fullContentsBytes, existingContent) {
			skipFullWrite = true
		}
	}

	if !skipFullWrite {
		f, err := os.Create(fullPath)
		if err != nil {
			return err
		}
		defer func() {
			err = f.Close()
			if err != nil {
				util.Warning("Error closing %s: %v", f.Name(), err)
			}
		}()

		_, err = f.Write(fullContentsBytes)
		if err != nil {
			return err
		}
	}

	return nil
}

// ReadDockerComposeYAML reads the rendered Docker Compose YAML file and assigns it to app.ComposeYaml
func (app *DdevApp) ReadDockerComposeYAML() error {
	path := app.DockerComposeFullRenderedYAMLPath()
	content, err := fileutil.ReadFileIntoString(path)
	if err != nil {
		return err
	}
	c, ok := parsedComposeFiles.Load(path)
	if !ok || c.(parsedCompose).content != content {
		project, err := dockerutil.CreateComposeProject(content)
		if err != nil {
			return err
		}
		c = parsedCompose{content: content, project: project}
		parsedComposeFiles.Store(path, c)
	}
	// Each app gets a copy it may change.
	app.ComposeYaml, err = c.(parsedCompose).project.WithServicesTransform(func(_ string, s composeTypes.ServiceConfig) (composeTypes.ServiceConfig, error) {
		return s, nil
	})
	return err
}

// parsedComposeFiles keeps each rendered compose file parsed while its content
// stays the same. Parsing one allocates megabytes, and `ddev gui` reads every
// project's every few seconds (#9275).
var parsedComposeFiles sync.Map

type parsedCompose struct {
	content string
	project *composeTypes.Project
}

// XDdevExtension represents the x-ddev extension data in docker-compose files
type XDdevExtension struct {
	ContainerUser        string   `mapstructure:"container-user"`
	DescribeInfo         string   `mapstructure:"describe-info"`
	DescribeURLPort      string   `mapstructure:"describe-url-port"`
	OmitDdevCertificates bool     `mapstructure:"omit-ddev-certificates"`
	OmitDdevLabels       bool     `mapstructure:"omit-ddev-labels"`
	PullImages           []string `mapstructure:"pull-images"`
	SSHShell             string   `mapstructure:"ssh-shell"`
}

// GetXDdevExtension retrieves the x-ddev extension for a given service from the ComposeYaml
func (app *DdevApp) GetXDdevExtension(serviceName string) XDdevExtension {
	var xDdev XDdevExtension
	// Set defaults for web and db services
	if serviceName == "web" || serviceName == "db" {
		xDdev.SSHShell = "bash"
	}
	// And check for user overrides
	if app.ComposeYaml != nil && app.ComposeYaml.Services != nil {
		if composeService, ok := app.ComposeYaml.Services[serviceName]; ok {
			found, err := composeService.Extensions.Get("x-ddev", &xDdev)
			if err != nil {
				util.WarningOnce("Invalid x-ddev in service %s: %v", serviceName, err)
			}
			if found {
				// Trim whitespace from all string fields
				xDdev.ContainerUser = strings.TrimSpace(xDdev.ContainerUser)
				xDdev.DescribeInfo = strings.TrimSpace(xDdev.DescribeInfo)
				xDdev.DescribeURLPort = strings.TrimSpace(xDdev.DescribeURLPort)
				for i, image := range xDdev.PullImages {
					xDdev.PullImages[i] = strings.TrimSpace(image)
				}
				xDdev.SSHShell = strings.TrimSpace(xDdev.SSHShell)
			}
		}
	}
	// Default to sh if no shell specified
	if xDdev.SSHShell == "" {
		xDdev.SSHShell = "sh"
	}
	// Append shell info to DescribeInfo if it's not the default
	hasCustomShell := false
	if serviceName == "web" || serviceName == "db" {
		hasCustomShell = xDdev.SSHShell != "bash"
	} else {
		hasCustomShell = xDdev.SSHShell != "sh"
	}
	if hasCustomShell {
		xDdev.DescribeInfo = strings.TrimSpace(fmt.Sprintf("%s\nShell: %s", xDdev.DescribeInfo, xDdev.SSHShell))
	}
	if xDdev.ContainerUser != "" {
		xDdev.DescribeInfo = strings.TrimSpace(fmt.Sprintf("%s\nUser: %s", xDdev.DescribeInfo, xDdev.ContainerUser))
	}
	return xDdev
}

// GetDdevLabels returns labels for DDEV resources. If app is nil, only global
// labels are returned. If app is provided, project-specific labels are added.
func GetDdevLabels(app *DdevApp) map[string]string {
	labels := dockerutil.GlobalDdevLabels()
	if app != nil {
		// Overrides the empty global value; used by poweroff, router, and db
		// to find containers belonging to this project.
		labels["com.ddev.site-name"] = app.GetName()
		// Used by GetActiveProjects to restore app.Type when NewApp() fails.
		labels["com.ddev.app-type"] = app.GetType()
		// Used to verify the running container matches the current project root
		// and to recover the project directory from a container's labels.
		labels["com.ddev.approot"] = app.GetAppRoot()
	}
	return labels
}

// injectDdevLabels stamps DDEV labels onto all services, build sections, and
// non-external networks in the project. If app is nil, global labels are used.
func injectDdevLabels(project *composeTypes.Project, app *DdevApp) {
	labels := GetDdevLabels(app)
	for name, service := range project.Services {
		var x XDdevExtension
		// The error is ignored because omit-ddev-labels still decodes when another field doesn't
		if found, _ := service.Extensions.Get("x-ddev", &x); found && x.OmitDdevLabels {
			continue // user opted this service out of DDEV labels
		}
		if service.Labels == nil {
			service.Labels = composeTypes.Labels{}
		}
		maps.Copy(service.Labels, labels)
		if service.Build != nil {
			if service.Build.Labels == nil {
				service.Build.Labels = composeTypes.Labels{}
			}
			maps.Copy(service.Build.Labels, labels)
		}
		project.Services[name] = service
	}
	for name, network := range project.Networks {
		if network.External {
			continue
		}
		if network.Labels == nil {
			network.Labels = composeTypes.Labels{}
		}
		maps.Copy(network.Labels, labels)
		project.Networks[name] = network
	}
}

// composeBindMounts lists each service's bind mounts as "service: source:target",
// including secrets and configs read from a file, which Docker also bind-mounts.
func composeBindMounts(project *composeTypes.Project) []string {
	var binds []string
	for name, service := range project.Services {
		for _, v := range service.Volumes {
			if v.Type == composeTypes.VolumeTypeBind {
				binds = append(binds, fmt.Sprintf("%s: %s:%s", name, v.Source, v.Target))
			}
		}
		for _, s := range service.Secrets {
			if file := project.Secrets[s.Source].File; file != "" {
				binds = append(binds, fmt.Sprintf("%s: secret %s from %s", name, s.Source, file))
			}
		}
		for _, c := range service.Configs {
			if file := project.Configs[c.Source].File; file != "" {
				binds = append(binds, fmt.Sprintf("%s: config %s from %s", name, c.Source, file))
			}
		}
	}
	slices.Sort(binds)
	return binds
}

// fixupComposeYaml makes minor changes to the `docker-compose config` output
// to make sure extra services are always compatible with ddev.
func fixupComposeYaml(project *composeTypes.Project, app *DdevApp) (*composeTypes.Project, error) {
	envFiles, err := app.EnvFiles()
	if err != nil {
		return project, err
	}

	// Ensure that some important network properties are not overridden by users
	if _, ok := project.Networks[dockerutil.NetName]; !ok {
		project.Networks[dockerutil.NetName] = composeTypes.NetworkConfig{}
	}
	if _, ok := project.Networks["default"]; !ok {
		project.Networks["default"] = composeTypes.NetworkConfig{}
	}
	for name, network := range project.Networks {
		if name == dockerutil.NetName {
			network.Name = dockerutil.NetName
			network.External = true
		} else if name == "default" {
			network.Name = app.GetDefaultNetworkName()
			network.External = false
		}
		project.Networks[name] = network
	}

	injectDdevLabels(project, app)
	setDefaultUmask(project)

	bindIP, err := dockerutil.GetDockerIP()
	if err != nil {
		return project, err
	}
	// On remote Docker hosts, the Docker IP (e.g. a cloud provider's public IP)
	// is not a valid bind address on the Docker host itself, so bind to all interfaces.
	if app.BindAllInterfaces || dockerutil.IsRemoteDockerHost() {
		bindIP = "0.0.0.0"
	}

	isPodman := dockerutil.IsPodman()
	isRootless := dockerutil.IsRootless()
	isDockerRootless := dockerutil.IsDockerRootless()
	isMutagenEnabled := app.IsMutagenEnabled()
	isNoBindMounts := globalconfig.DdevGlobalConfig.NoBindMounts
	isSELinux := dockerutil.IsSELinux()
	uid, gid, _ := dockerutil.GetContainerUser()
	userGroup := uid + ":" + gid

	hostDockerInternal := dockerutil.GetHostDockerInternal()
	hasCA := hostCAROOT() != ""

	// Ensure all services have required networks and environment variables
	for name, service := range project.Services {
		// Compose rejects networks combined with network_mode, and Docker
		// rejects extra_hosts on a container sharing another's network namespace.
		sharesNetNS := strings.HasPrefix(service.NetworkMode, "service:") || strings.HasPrefix(service.NetworkMode, "container:")
		if service.NetworkMode == "" {
			// Compose registers the service name as an alias on every network, so on
			// the shared ddev_default "db" would match every project's db. Keep short
			// names to the project network; ddev-<project>-<service> still reaches
			// other projects. Respect a use_service_name_alias the user set.
			ddevNet := service.Networks[dockerutil.NetName]
			if ddevNet == nil {
				ddevNet = &composeTypes.ServiceNetworkConfig{}
			}
			if ddevNet.UseServiceNameAlias == nil {
				ddevNet.UseServiceNameAlias = new(false)
			}
			service.Networks[dockerutil.NetName] = ddevNet
			if _, ok := service.Networks["default"]; !ok {
				service.Networks["default"] = nil
			}
		}

		// `ddev exec -s`, the router and `ddev describe` find containers by this name.
		// Compose rejects a fixed container_name on a scaled service.
		if containerName := GetContainerName(app, name); service.GetScale() <= 1 && service.ContainerName != containerName {
			if service.ContainerName != "" {
				util.WarningOnce("Service '%s' in project '%s' sets container_name '%s'; DDEV uses '%s' instead. Remove container_name, or set it to 'ddev-${DDEV_SITENAME}-%s' for older DDEV versions.", name, app.Name, service.ContainerName, containerName, name)
			}
			service.ContainerName = containerName
		}
		// Docker rejects hostname with container:/service: network modes, and
		// a container whose hostname exceeds 63 characters fails to start.
		if hostname := app.Name + "-" + name; service.Hostname == "" && service.NetworkMode == "" && len(hostname) <= 63 {
			service.Hostname = hostname
		}

		// Set up host.docker.internal based on DDEV's standard approach
		if hostDockerInternal.ExtraHost != "" && !sharesNetNS {
			if service.ExtraHosts == nil {
				service.ExtraHosts = composeTypes.HostsList{}
			}
			if service.ExtraHosts["host.docker.internal"] == nil {
				service.ExtraHosts["host.docker.internal"] = []string{}
			}
			if !slices.Contains(service.ExtraHosts["host.docker.internal"], hostDockerInternal.ExtraHost) {
				service.ExtraHosts["host.docker.internal"] = append(service.ExtraHosts["host.docker.internal"], hostDockerInternal.ExtraHost)
			}
		}
		service.Environment["HOST_DOCKER_INTERNAL_IP"] = &hostDockerInternal.IPAddress

		// Node.js ignores the system bundle.
		if _, ok := service.Environment[nodeCAEnvName]; !ok && hasCA && trustsDdevCertificates(service) {
			caPath := CAContainerPath
			service.Environment[nodeCAEnvName] = &caPath
		}

		// Add environment variables from .env files to services
		for _, envFile := range filterEnvFilesForTarget(envFiles, name) {
			envMap, _, err := ReadProjectEnvFile(envFile)
			if err != nil && !os.IsNotExist(err) {
				util.Failed("Unable to read %s file: %v", envFile, err)
			}
			for envKey, envValue := range envMap {
				val := envValue
				service.Environment[envKey] = &val
			}
		}
		// Pass NO_COLOR to containers
		if !output.ColorsEnabled() && service.Environment["NO_COLOR"] == nil {
			noColor := os.Getenv("NO_COLOR")
			service.Environment["NO_COLOR"] = &noColor
		}

		if isRootless && service.User == userGroup {
			if dockerutil.UseKeepID() {
				// Podman: set the user namespace mode for the container
				// https://docs.podman.io/en/v4.6.1/markdown/options/userns.container.html#userns-mode
				service.UserNSMode = "keep-id"
			} else if isDockerRootless {
				// Docker rootless maps the host user to container UID 0, so
				// bind-mounted files (including .git) appear root-owned. Run as root for consistency.
				if name == "web" && !isNoBindMounts {
					service.User = "0:0"
				}
			}
		}

		if isPodman {
			if service.Links != nil || service.ExternalLinks != nil {
				util.WarningOnce("Podman does not support 'links' or 'external_links'. These options will be ignored for service '%s' in project '%s'.", name, app.Name)
			}
			service.Links = nil
			service.ExternalLinks = nil

			if service.HealthCheck != nil {
				// can't set healthcheck.start_interval as this feature requires Docker Engine v25 or later
				if service.HealthCheck.StartInterval != nil {
					service.HealthCheck.StartInterval = nil
				}
				if service.HealthCheck.Test == nil {
					util.WarningOnce("Service %s in project %s defines a healthcheck without a 'test' command. Podman may not execute it correctly.", name, app.Name)
				}
			}
		}

		if isPodman || isRootless {
			// "ping" command needs extra capability
			if !slices.Contains(service.CapAdd, "NET_RAW") {
				service.CapAdd = append(service.CapAdd, "NET_RAW")
			}
		}

		// Mutagen uses `docker cp` to install its agent; under rootless Docker this triggers
		// `remount-ro ... operation not permitted` when restoring RO bind mounts (user-namespace
		// mount flags are locked by the kernel). Drop read_only on bind mounts to avoid this.
		if isDockerRootless && isMutagenEnabled && name == "web" {
			for i, vol := range service.Volumes {
				if vol.Type == composeTypes.VolumeTypeBind && vol.ReadOnly {
					vol.ReadOnly = false
					service.Volumes[i] = vol
				}
			}
		}

		// Add-on services often mount the project .ddev directory, which
		// remote Docker can't see, so give them the copy web and db use
		if isNoBindMounts {
			for i, vol := range service.Volumes {
				if vol.Type == composeTypes.VolumeTypeBind && filepath.Clean(vol.Source) == app.AppConfDir() {
					service.Volumes[i] = composeTypes.ServiceVolumeConfig{
						Type:     composeTypes.VolumeTypeVolume,
						Source:   "ddev-config",
						Target:   vol.Target,
						ReadOnly: vol.ReadOnly,
					}
				}
			}
		}

		// compose-go doesn't derive `build.platforms` from the service-level
		// `platform`, so add it here to build an image matching the requested
		// architecture. See https://github.com/ddev/ddev/issues/8578.
		if service.Platform != "" && service.Build != nil && !slices.Contains(service.Build.Platforms, service.Platform) {
			service.Build.Platforms = append(service.Build.Platforms, service.Platform)
		}

		// Add SELinux labels to bind mounts when SELinux is enabled
		if isSELinux {
			for i, vol := range service.Volumes {
				if vol.Type == composeTypes.VolumeTypeBind {
					// Initialize Bind struct if needed
					if vol.Bind == nil {
						vol.Bind = &composeTypes.ServiceVolumeBind{}
					}
					if vol.Bind.SELinux == "" {
						// Use "z" (shared) label for bind mounts
						// This allows multiple containers to share the same volume
						vol.Bind.SELinux = composeTypes.SELinuxShared
						// And set CreateHostPath to true, because SELinux doesn't work without it
						// See https://github.com/docker/compose/issues/13396
						vol.Bind.CreateHostPath = true
					}
					service.Volumes[i] = vol
				}
			}
		}

		project.Services[name] = service
	}

	// Any service's .env files can add router ports, so choose host ports only
	// after the loop above has merged them all.
	hostPorts := newHostPortAllocator(app, project)
	for name, service := range project.Services {
		// Assign the host_ip for each port if it's not already set.
		// This is needed for custom-defined user ports. For example:
		// ports:
		//   - 3000:3000
		// Without this, Docker doesn't add a Docker IP, like this:
		// ports:
		//   - 127.0.0.1:3000:3000
		for i, port := range service.Ports {
			if port.HostIP == "" {
				port.HostIP = bindIP
			}
			if hasUnspecifiedHostPort(port.Published) {
				port.Published = hostPorts.assignHostPort(name, port)
			}
			service.Ports[i] = port
		}
	}

	return project, nil
}

// hasUnspecifiedHostPort reports whether a published port leaves the host side to
// the engine. Compose renders an omitted published port as "0" after the first
// start, so a project's second render carries "0" instead of "".
func hasUnspecifiedHostPort(published string) bool {
	return published == "" || published == "0"
}

// setDefaultUmask gives every service umask 022 unless it sets its own. Docker
// Engine 29.6+ otherwise runs exec processes and healthchecks with umask 0000
// when dockerd starts containerd. Engines before 29.8 reject the option.
// See https://github.com/ddev/ddev/issues/8986
func setDefaultUmask(project *composeTypes.Project) {
	if err := dockerutil.CheckDockerVersion(dockerutil.DockerVersionMatrix{APIVersion: "1.56", Version: "29.8"}); err != nil {
		return
	}
	for name, service := range project.Services {
		if service.Umask == nil {
			service.Umask = new(uint32(0o022))
			project.Services[name] = service
		}
	}
}
