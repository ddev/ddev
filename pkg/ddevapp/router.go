package ddevapp

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"time"

	ddevImages "github.com/ddev/ddev/pkg/docker"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/netutil"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/output"
	"github.com/ddev/ddev/pkg/util"
	"github.com/ddev/ddev/pkg/versionconstants"
	"github.com/docker/compose/v5/cmd/display"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/api/types/container"
)

// RouterComposeProjectName is the docker-compose project name of ~/.ddev/.router-compose.yaml.
// MinRouterSubstitutePort and MaxRouterSubstitutePort bound the router's
// substitute ports, kept below the kernel's ephemeral range for the same reason
// as MinHostPort.
const (
	RouterComposeProjectName = "ddev-router"
	MinRouterSubstitutePort  = 30000
	MaxRouterSubstitutePort  = 32000
)

// RouterTraefikVolume holds the router's Traefik config, certs and acme.json.
// Only the router mounts it, so nothing that writes to ddev-global-cache can
// change acme.json's mode. RouterTraefikDir is where the router mounts it, the
// path that predates the volume and that users' Traefik config refers to.
const (
	RouterTraefikVolume = "ddev-router-traefik"
	RouterTraefikDir    = "/mnt/ddev-global-cache/traefik"
)

// RouterSubstitutePortsAssigned is used when we have assigned a substitute port
// but it may not yet be occupied. A map is used just to make it easy
// to detect if it's there, the value in the map is not used.
var RouterSubstitutePortsAssigned = make(map[int]bool)

// RouterPortSubstitutionsLabel records which substitute port stands in for
// which standard router port, as "80=30000,443=30001".
//
// The router binds substitute ports as <port>:<port>, so nothing else on
// the container says that 30000 is the specified alternate for port 80. Used by
// GetAvailableRouterPort() to keep a substitute after the process occupying
// the standard port goes away.
const RouterPortSubstitutionsLabel = "com.ddev.router-port-substitutions"

// RouterPortSubstitutions remembers substitutions decided by this
// process that may not yet have been written to the router's
// RouterPortSubstitutionsLabel; the label is only written when the router
// container is created or recreated. Exported so tests can reset it to
// simulate a fresh ddev process, the same way RouterSubstitutePortsAssigned is.
var RouterPortSubstitutions = make(map[string]string)

// RouterComposeYAMLPath returns the full filepath to the routers docker-compose yaml file.
func RouterComposeYAMLPath() string {
	globalDir := globalconfig.GetGlobalDdevDir()
	dest := filepath.Join(globalDir, ".router-compose.yaml")
	return dest
}

// FullRenderedRouterComposeYAMLPath returns the path of the full rendered .router-compose-full.yaml
func FullRenderedRouterComposeYAMLPath() string {
	globalDir := globalconfig.GetGlobalDdevDir()
	dest := filepath.Join(globalDir, ".router-compose-full.yaml")
	return dest
}

// IsRouterDisabled returns true if the router is disabled
func IsRouterDisabled(app *DdevApp) bool {
	return nodeps.ArrayContainsString(app.GetOmittedContainers(), globalconfig.DdevRouterContainer)
}

// RemoveRouterContainer stops and removes the ddev-router container.
func RemoveRouterContainer() error {
	defer dockerutil.AcquireGlobalLock("ddev-router setup")()
	return removeRouterContainer()
}

// removeRouterContainer is RemoveRouterContainer for callers that already hold the global lock.
func removeRouterContainer() error {
	_, err := FindDdevRouter()
	if err != nil {
		// Router not found, nothing to remove
		return nil
	}
	err = dockerutil.RemoveContainer(nodeps.RouterContainer)
	if err != nil {
		if ok := dockerutil.IsErrNotFound(err); !ok {
			return err
		}
	}
	return nil
}

// StartDdevRouter ensures the router is running.
func StartDdevRouter() (err error) {
	RunUpgradeCheck()
	start := time.Now()
	var wait *output.WaitTimer
	defer func() {
		if wait != nil && err != nil {
			wait.Complete(err)
		}
	}()

	// The check-then-act below must not interleave with another project's start.
	// Released before the waits for router health.
	unlock := dockerutil.AcquireGlobalLock("ddev-router setup")
	defer unlock()

	// Kill the router if not running or if its image is outdated, so it restarts fresh.
	// Use HasSuffix to handle registry prefixes (e.g. docker.io/) that Podman includes in image names.
	router, err := FindDdevRouter()
	if router != nil && err == nil && (router.State != "running" || !strings.HasSuffix(router.Image, ddevImages.GetRouterImage())) {
		err = dockerutil.RemoveContainer(nodeps.RouterContainer)
		if err != nil {
			return err
		}
		router = nil
	}

	activeApps := GetActiveProjects()

	// Port changes require a full recreation (published ports can't change on a
	// live container); hostname changes only need the network aliases refreshed.
	needsRecreation := router == nil || err != nil || router.State != "running"
	routerPorts := determineRouterPorts(activeApps)
	hostnamesChanged := false
	if !needsRecreation {
		existingPorts, portErr := dockerutil.GetBoundHostPorts(router.ID)
		existingHostnames, aliasErr := dockerutil.GetRouterNetworkAliases(router.ID)
		// The monitor port is bound by the router but omitted by determineRouterPorts.
		neededPorts := append(slices.Clone(routerPorts), assignTraefikMonitorPort(router, existingPorts, routerPorts))
		switch {
		case portErr != nil || aliasErr != nil:
			needsRecreation = true
		case !PortsMatch(existingPorts, neededPorts):
			needsRecreation = true
		default:
			hostnamesChanged = !HostnamesMatch(existingHostnames, determineRouterHostnames(activeApps))
		}
	} else {
		assignTraefikMonitorPort(nil, nil, routerPorts)
	}

	if needsRecreation {
		// Not a wait line: compose's progress display would overwrite it.
		output.UserOut.Printf("Starting %s, pushing config...", nodeps.RouterContainer)
		routerComposeFullPath, err := generateRouterCompose(activeApps)
		if err != nil {
			return err
		}
		err = PushGlobalTraefikConfig(activeApps)
		if err != nil {
			return fmt.Errorf("failed to push global Traefik config: %v", err)
		}

		err = CheckRouterPorts(activeApps)
		if err != nil {
			return fmt.Errorf("unable to listen on required ports, %v\n%s", err, portConflictHelp(err))
		}

		// Run docker-compose up -d against the ddev-router full compose file
		routerProject, loadErr := dockerutil.LoadComposeProject([]string{routerComposeFullPath}, api.ProjectLoadOptions{
			ProjectName: RouterComposeProjectName,
		})
		if loadErr != nil {
			return fmt.Errorf("failed to start ddev-router: %v", loadErr)
		}
		upCtx, routerSvc, svcErr := dockerutil.NewComposeService()
		if svcErr != nil {
			return fmt.Errorf("failed to start ddev-router: %v", svcErr)
		}
		defer dockerutil.CloseComposeService(routerSvc)
		progress := display.ModeQuiet
		if globalconfig.DdevVerbose {
			progress = display.ModePlain
		}
		err = routerSvc.Up(upCtx, routerProject, api.UpOptions{
			Create: api.CreateOptions{
				Build:         &api.BuildOptions{Progress: progress},
				RemoveOrphans: true,
			},
			Start: api.StartOptions{Project: routerProject},
		})
		if err != nil {
			// util.Debug would still run the commands that build its message.
			if port, ok := netutil.BindErrorPort(err); ok && globalconfig.DdevDebug {
				util.Debug("Sockets on host port %s:\n%s", port, netutil.DescribePortHolders(port))
			}
			return fmt.Errorf("failed to start ddev-router: %v", err)
		}
	} else {
		wait = output.StartWaitSince(fmt.Sprintf("%s already running, pushing new config", nodeps.RouterContainer), start)

		// Update network aliases in place rather than recreating the container.
		// Starting any project with a new hostname changes the router's aliases,
		// so without this every additional project start would recreate the router.
		if hostnamesChanged {
			neededHostnames := determineRouterHostnames(activeApps)
			util.Debug("Updating router network aliases in place to %v", neededHostnames)
			if err = dockerutil.UpdateContainerNetworkAliases(router.ID, dockerutil.NetName, neededHostnames); err != nil {
				return fmt.Errorf("failed to update router network aliases: %v", err)
			}
		}

		// Even if we don't recreate, update the Traefik config for the new project
		err = PushGlobalTraefikConfig(activeApps)
		if err != nil {
			return fmt.Errorf("failed to push global Traefik config: %v", err)
		}
	}
	unlock()

	// Force the healthcheck to run and wait for Traefik to load the new config.
	// If this succeeds, the router is already verified healthy with the new
	// config, so we can skip the ContainerWait polling below.
	if !needsRecreation {
		if err = ClearRouterHealthcheck(); err != nil {
			return err
		}
	}

	// When the router was freshly started, wait for Docker to report it healthy.
	// Skip this when ClearRouterHealthcheck already verified health synchronously.
	if needsRecreation {
		label := map[string]string{
			"com.docker.compose.service": nodeps.RouterContainer,
			"com.docker.compose.oneoff":  "False",
		}
		// Normally the router comes right up, but when
		// it has to do let's encrypt updates, it can take
		// some time.
		routerWaitTimeout := 60
		if globalconfig.DdevGlobalConfig.UseLetsEncrypt {
			routerWaitTimeout = 180
		}
		wait = output.StartWait(fmt.Sprintf("Waiting for %s to become ready", nodeps.RouterContainer))
		util.Debug("Router wait: checking for container with labels %v, polling every 500ms for healthy status", label)
		logOutput, err := dockerutil.ContainerWait(routerWaitTimeout, label)
		if err != nil {
			elapsed := wait.Complete(err)
			wait = nil
			return fmt.Errorf("ddev-router failed to become ready after %.1fs; log=%s, err=%v", elapsed.Seconds(), logOutput, err)
		}
	}
	wait.Done(nil, "ready")
	wait = nil
	// Reconnecting the router to update its aliases can leave Docker Desktop
	// forwarding its ports to a stale target, just as recreating it can.
	if needsRecreation || hostnamesChanged {
		warnUnreachableRouterPorts()
	}

	util.Verbose("Getting traefik error output")
	traefikErr := GetRouterConfigErrors()
	if traefikErr != "" {
		util.Warning("Warning: There are router configuration problems:\n%s", traefikErr)
		util.Warning("For help go to: %s", versionconstants.DocsURL("users/extend/traefik-router/#troubleshooting-traefik-routing"))
	}

	return nil
}

// warnUnreachableRouterPorts warns when a port the router publishes doesn't
// answer on the host. A healthy router can still be unreachable when the
// Docker provider fails to forward a port, as Lima does on Linux for ports
// below net.ipv4.ip_unprivileged_port_start, and as Docker Desktop on macOS
// sometimes does after the router's network endpoint changes.
func warnUnreachableRouterPorts() {
	router, err := FindDdevRouter()
	if err != nil || router == nil {
		return
	}
	ports, err := dockerutil.GetBoundHostPorts(router.ID)
	if err != nil {
		return
	}
	// Providers like Lima set up forwarding shortly after the container starts.
	var unreachable []string
	for range 10 {
		unreachable = slices.DeleteFunc(slices.Clone(ports), func(p string) bool { return !netutil.IsPortUnreachable(p) })
		if len(unreachable) == 0 {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	util.Warning("%s is running, but nothing answers on host port(s) %s, so projects may not be reachable there. Your Docker provider may not be forwarding them; see %s", nodeps.RouterContainer, strings.Join(unreachable, ", "), versionconstants.DocsURL("users/usage/troubleshooting/#router-ports-not-reachable"))
}

// ensureRouterTraefikVolume creates RouterTraefikVolume if missing, seeding it
// from ddev-global-cache/traefik so an existing acme.json keeps its
// Let's Encrypt certificates. A failed seed removes the volume so the next
// router start tries again.
func ensureRouterTraefikVolume() error {
	if dockerutil.VolumeExists(RouterTraefikVolume) {
		return nil
	}
	if _, err := dockerutil.CreateVolume(RouterTraefikVolume, "local", nil, nil); err != nil {
		return fmt.Errorf("failed to create volume %s: %v", RouterTraefikVolume, err)
	}
	if !dockerutil.VolumeExists("ddev-global-cache") {
		return nil
	}

	uid, gid, _ := dockerutil.GetContainerUser()
	c := fmt.Sprintf(`set -eu
if [ -d /mnt/old/traefik ]; then cp -a /mnt/old/traefik/. /mnt/new/; fi
chown -R %[1]s:%[2]s /mnt/new
if [ -f /mnt/new/acme.json ]; then chmod 600 /mnt/new/acme.json; fi`, uid, gid)
	labels := map[string]string{}
	if dockerutil.UseKeepID() {
		labels["com.ddev.userns"] = "keep-id"
	}
	binds := []string{"ddev-global-cache:/mnt/old:ro", RouterTraefikVolume + ":/mnt/new"}
	_, out, err := dockerutil.RunSimpleContainer(versionconstants.UtilitiesImage, "seed-router-traefik-"+util.RandString(6), []string{"bash", "-c", c}, nil, nil, binds, "0", true, false, labels, nil, nil)
	if err != nil {
		_ = dockerutil.RemoveVolume(RouterTraefikVolume)
		return fmt.Errorf("failed to copy ddev-global-cache/traefik into volume %s: %v; output='%s'", RouterTraefikVolume, err, out)
	}
	util.Debug("Seeded volume %s from ddev-global-cache/traefik", RouterTraefikVolume)
	return nil
}

// removeRouterTraefikFiles removes shell globs relative to RouterTraefikDir.
// It goes through the router when it runs, because a helper container must not
// attach a volume a running container holds.
func removeRouterTraefikFiles(globs []string) {
	var paths []string
	for _, g := range globs {
		paths = append(paths, RouterTraefikDir+"/"+g)
	}
	c := "rm -rf " + strings.Join(paths, " ")
	util.Debug("Removing router files with command '%s'", c)
	if router, err := FindDdevRouter(); err == nil && router.State == "running" {
		if _, stderr, err := dockerutil.Exec(router.ID, c, "0"); err != nil {
			util.Warning("Unable to remove router files with '%s': %v; stderr='%s'", c, err, stderr)
		}
		return
	}
	binds := routerTraefikBinds()
	if binds == nil {
		return
	}
	_, out, err := dockerutil.RunSimpleContainer(versionconstants.UtilitiesImage, "remove-router-files-"+util.RandString(6), []string{"sh", "-c", c}, []string{}, []string{}, binds, "", true, false, map[string]string{`com.ddev.site-name`: ""}, nil, nil)
	if err != nil {
		util.Warning("Unable to remove router files with '%s': %v; output='%s'", c, err, out)
	}
}

// routerTraefikBinds mounts RouterTraefikVolume at RouterTraefikDir for a
// cleanup container. It mounts nothing when the volume is missing, because
// mounting would create it empty and skip the seeding in ensureRouterTraefikVolume.
func routerTraefikBinds() []string {
	if !dockerutil.VolumeExists(RouterTraefikVolume) {
		return nil
	}
	return []string{RouterTraefikVolume + ":" + RouterTraefikDir}
}

// generateRouterCompose() generates the ~/.ddev/.router-compose.yaml and ~/.ddev/.router-compose-full.yaml
func generateRouterCompose(activeApps []*DdevApp) (string, error) {
	exposedPorts := determineRouterPorts(activeApps)

	routerComposeBasePath := RouterComposeYAMLPath()
	routerComposeFullPath := FullRenderedRouterComposeYAMLPath()

	var doc bytes.Buffer
	f, ferr := os.Create(routerComposeBasePath)
	if ferr != nil {
		return "", ferr
	}
	defer util.CheckClose(f)

	dockerIP, _ := dockerutil.GetDockerIP()
	// On remote Docker hosts, the Docker IP (e.g. a cloud provider's public IP)
	// is not a valid bind address on the Docker host itself, so bind to all interfaces.
	if dockerutil.IsRemoteDockerHost() {
		dockerIP = "0.0.0.0"
	}

	uid, gid, username := dockerutil.GetContainerUser()
	timezone, _ := util.GetLocalTimezone()

	// Carry forward substitutions from the existing router plus ones decided
	// by this process, dropping any whose substitute port no active project
	// still exposes.
	oldRouter, _ := FindDdevRouter()
	portSubstitutions := knownRouterPortSubstitutions(oldRouter)
	monitorPort := traefikMonitorPort(oldRouter)
	for proposed, substitute := range portSubstitutions {
		if substitute != monitorPort && !nodeps.ArrayContainsString(exposedPorts, substitute) {
			delete(portSubstitutions, proposed)
		}
	}

	templateVars := map[string]any{
		"Username":                   username,
		"UID":                        uid,
		"GID":                        gid,
		"router_image":               ddevImages.GetRouterImage(),
		"ports":                      exposedPorts,
		"router_bind_all_interfaces": globalconfig.DdevGlobalConfig.RouterBindAllInterfaces || dockerutil.IsRemoteDockerHost(),
		"dockerIP":                   dockerIP,
		"Router":                     globalconfig.DdevGlobalConfig.Router,
		"TraefikMonitorPort":         monitorPort,
		"Timezone":                   timezone,
		"Hostnames":                  determineRouterHostnames(activeApps),
		"IsPodman":                   dockerutil.IsPodman(),
		"IsRootless":                 dockerutil.IsRootless(),
		"UseKeepID":                  dockerutil.UseKeepID(),
		"PortSubstitutionsLabel":     RouterPortSubstitutionsLabel,
		"PortSubstitutions":          formatRouterPortSubstitutions(portSubstitutions),
	}

	t, err := template.New("router_compose_template.yaml").Funcs(getTemplateFuncMap()).ParseFS(bundledAssets, "router_compose_template.yaml")
	if err != nil {
		return "", err
	}

	err = t.Execute(&doc, templateVars)
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(doc.String())
	if err != nil {
		return "", err
	}

	userFiles, err := filepath.Glob(filepath.Join(globalconfig.GetGlobalDdevDir(), "router-compose.*.yaml"))
	if err != nil {
		return "", err
	}
	files := append([]string{RouterComposeYAMLPath()}, userFiles...)
	project, err := dockerutil.LoadComposeProject(files, api.ProjectLoadOptions{
		ProjectName: RouterComposeProjectName,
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
	// router-compose.*.yaml can hold secrets such as DNS API tokens, which end up here.
	if err = os.WriteFile(routerComposeFullPath, fullContentsBytes, 0600); err != nil {
		return "", err
	}
	// os.WriteFile keeps the mode of an existing file, such as one written as 0644 by older versions.
	if err = os.Chmod(routerComposeFullPath, 0600); err != nil {
		return "", err
	}

	return routerComposeFullPath, nil
}

// FindDdevRouter uses FindContainerByLabels to get our router container and
// return it.
func FindDdevRouter() (*container.Summary, error) {
	containerQuery := map[string]string{
		"com.docker.compose.service": nodeps.RouterContainer,
		"com.docker.compose.oneoff":  "False",
	}
	c, err := dockerutil.FindContainerByLabels(containerQuery)
	if err != nil {
		return nil, fmt.Errorf("failed to execute findContainersByLabels, %v", err)
	}
	if c == nil {
		return nil, fmt.Errorf("no ddev-router was found")
	}
	return c, nil
}

// PortsMatch returns true if the existing ports contain all the needed ports.
// It's fine for the router to have extra ports bound (from other projects that have stopped),
// we only need to recreate the router when it's missing ports we need.
func PortsMatch(existingPorts, neededPorts []string) bool {
	// Create a map of existing ports for quick lookup
	existingMap := make(map[string]bool)
	for _, port := range existingPorts {
		existingMap[port] = true
	}

	// Check if all needed ports are in existing ports
	for _, port := range neededPorts {
		if !existingMap[port] {
			return false
		}
	}

	return true
}

// HostnamesMatch returns true if the existing hostnames contain all the needed hostnames.
// It's fine for the router to have extra hostnames (from other projects that have stopped),
// we only need to recreate the router when it's missing hostnames we need.
func HostnamesMatch(existingHostnames, neededHostnames []string) bool {
	// Create a map of existing hostnames for quick lookup
	existingMap := make(map[string]bool)
	for _, hostname := range existingHostnames {
		existingMap[hostname] = true
	}

	// Check if all needed hostnames are in existing hostnames
	for _, hostname := range neededHostnames {
		if !existingMap[hostname] {
			return false
		}
	}

	return true
}

// RenderRouterStatus returns a user-friendly string showing router-status
func RenderRouterStatus() (string, string) {
	var renderedStatus, errorInfo string
	if !nodeps.ArrayContainsString(globalconfig.DdevGlobalConfig.OmitContainersGlobal, globalconfig.DdevRouterContainer) {
		status := getRouterHealthStatus()

		switch status {
		case "exited", string(container.Unhealthy):
			errorInfo = "The router is not healthy, your projects may not be accessible, " +
				"if it doesn't become healthy, run 'ddev poweroff && ddev start' on a project to recreate it."
			if status == string(container.Unhealthy) {
				if _, logOutput := GetRouterStatus(); logOutput != "" {
					errorInfo = errorInfo + "\n" + logOutput
				}
			}
		case string(container.Healthy):
			// If there are router configuration errors, show them
			if configErrors := GetRouterConfigErrors(); configErrors != "" {
				errorInfo = fmt.Sprintf("Detected configuration error(s):\n%s", configErrors)
			}
		}
		renderedStatus = FormatSiteStatus(status)
	} else {
		renderedStatus = "disabled"
	}
	return renderedStatus, errorInfo
}

func getRouterHealthStatus() string {
	c, err := FindDdevRouter()
	if err != nil || c == nil {
		return SiteStopped
	}
	return dockerutil.GetContainerHealthStatus(c)
}

// GetRouterStatus returns router status and warning if not
// running or healthy, as applicable.
// return status and most recent log
func GetRouterStatus() (string, string) {
	var status, logOutput string
	c, err := FindDdevRouter()

	if err != nil || c == nil {
		status = SiteStopped
	} else {
		status, logOutput = dockerutil.GetContainerHealth(c)
	}

	return status, logOutput
}

// GetRouterConfigErrors reads traefik configuration errors from the router container
func GetRouterConfigErrors() string {
	router, err := FindDdevRouter()
	if err != nil || router == nil {
		return ""
	}

	traefikErr, _, _ := dockerutil.Exec(router.ID, "cat /tmp/ddev-traefik-errors.txt 2>/dev/null || true", "0")
	return strings.TrimSpace(traefikErr)
}

// ClearRouterHealthcheck forces the router healthcheck to run immediately by
// removing the healthy marker and error file, then executing the healthcheck.
// This ensures the router status reflects the current configuration state.
func ClearRouterHealthcheck() error {
	router, err := FindDdevRouter()
	if err != nil || router == nil {
		// Router not found or error - nothing to clear
		return nil
	}

	util.Verbose("Forcing router healthcheck to clear status")
	uid, _, _ := dockerutil.GetContainerUser()
	_, _, err = dockerutil.Exec(router.ID, "rm -f /tmp/healthy /tmp/ddev-traefik-errors.txt && /healthcheck.sh", uid)
	if err != nil {
		return fmt.Errorf("router healthcheck failed: %v", err)
	}
	return nil
}

// determineRouterHostnames returns a list of all hostnames for all active projects
func determineRouterHostnames(activeApps []*DdevApp) []string {
	var routerHostnames []string

	for _, app := range activeApps {
		_, hostnames, err := detectAppRouting(app)
		if err != nil {
			util.Verbose("Unable to determine hostnames for '%s' project: %v", app.Name, err)
			continue
		}
		routerHostnames = append(routerHostnames, hostnames...)
	}
	routerHostnames = util.SliceToUniqueSlice(&routerHostnames)
	return routerHostnames
}

// determineRouterPorts returns a list of port mappings retrieved from ports from
// configuration files of all active projects, plus running site
// containers defining HTTP_EXPOSE and HTTPS_EXPOSE env var.
// It is only useful to call this when containers are actually running, before
// starting ddev-router (so that we can bind the port mappings needed
func determineRouterPorts(activeApps []*DdevApp) []string {
	var routerPorts []string

	// Add ports from configuration files of all active projects
	routerPorts = append(routerPorts, getConfigBasedRouterPorts(activeApps)...)

	// Add ports from running containers
	routerPorts = append(routerPorts, getContainerBasedRouterPorts()...)

	// Remove duplicates
	seen := make(map[string]bool)
	var uniquePorts []string
	for _, port := range routerPorts {
		if !seen[port] {
			seen[port] = true
			uniquePorts = append(uniquePorts, port)
		}
	}

	slices.Sort(uniquePorts)

	return uniquePorts
}

// getConfigBasedRouterPorts collects port mappings from configuration files of all active projects
func getConfigBasedRouterPorts(activeApps []*DdevApp) []string {
	var routerPorts []string

	for _, app := range activeApps {
		if app.ComposeYaml == nil || app.ComposeYaml.Services == nil {
			continue
		}
		// Extract ports from compose services
		for _, service := range app.ComposeYaml.Services {
			if service.Environment == nil {
				continue
			}

			var exposePorts []string

			if httpExposePtr, ok := service.Environment["HTTP_EXPOSE"]; ok && httpExposePtr != nil {
				if httpExpose := *httpExposePtr; httpExpose != "" {
					ports := strings.Split(httpExpose, ",")
					exposePorts = append(exposePorts, ports...)
				}
			}

			if httpsExposePtr, ok := service.Environment["HTTPS_EXPOSE"]; ok && httpsExposePtr != nil {
				if httpsExpose := *httpsExposePtr; httpsExpose != "" {
					ports := strings.Split(httpsExpose, ",")
					exposePorts = append(exposePorts, ports...)
				}
			}

			routerPorts = ProcessExposePorts(exposePorts, routerPorts)
		}
	}

	return routerPorts
}

// getContainerBasedRouterPorts collects port mappings from running site containers
func getContainerBasedRouterPorts() []string {
	var routerPorts []string

	containers, err := dockerutil.FindContainersWithLabel("com.ddev.site-name")
	if err != nil {
		util.Failed("Failed to retrieve containers for determining port mappings: %v", err)
	}

	for _, c := range containers {
		if _, ok := c.Labels["com.ddev.site-name"]; ok {
			if c.State != "running" {
				continue
			}
			var exposePorts []string

			httpPorts := dockerutil.GetContainerEnv("HTTP_EXPOSE", c)
			if httpPorts != "" {
				ports := strings.Split(httpPorts, ",")
				exposePorts = append(exposePorts, ports...)
			}

			httpsPorts := dockerutil.GetContainerEnv("HTTPS_EXPOSE", c)
			if httpsPorts != "" {
				ports := strings.Split(httpsPorts, ",")
				exposePorts = append(exposePorts, ports...)
			}

			routerPorts = ProcessExposePorts(exposePorts, routerPorts)
		}
	}

	return routerPorts
}

// ProcessExposePorts processes HTTP_EXPOSE and HTTPS_EXPOSE port strings and returns
// a list of external ports that need to be bound by the router.
// It handles port pair formats like "8080:80" or "8080" and validates the format.
func ProcessExposePorts(exposePorts []string, routerPorts []string) []string {
	for _, exposePortPair := range exposePorts {
		// Ports defined as hostPort:containerPort allow for router to configure upstreams
		// for containerPort, with server listening on hostPort.
		// Exposed ports for router should be hostPort:hostPort so router
		// can determine on which port a request came in
		// and route the request to the correct upstream
		exposePort := ""
		var ports []string

		// Each port pair should be of the form <number>:<number> or <number>
		// It's possible to have received a malformed HTTP_EXPOSE or HTTPS_EXPOSE from
		// some random container, so don't break if that happens.
		if !regexp.MustCompile(`^[0-9]+(:[0-9]+)?$`).MatchString(exposePortPair) {
			continue
		}

		if strings.Contains(exposePortPair, ":") {
			ports = strings.Split(exposePortPair, ":")
		} else {
			// HTTP_EXPOSE and HTTPS_EXPOSE can be a single port, meaning port:port
			ports = []string{exposePortPair, exposePortPair}
		}
		exposePort = ports[0]

		var match bool
		for _, routerPort := range routerPorts {
			if exposePort == routerPort {
				match = true
			}
		}

		// If no match, we are adding a new port mapping
		if !match {
			routerPorts = append(routerPorts, exposePort)
		}
	}

	return routerPorts
}

// routerPortInUseError reports a router port that another process holds.
type routerPortInUseError struct{ port string }

func (e routerPortInUseError) Error() string {
	return fmt.Sprintf("port %s is already in use", e.port)
}

// portConflictHelp says how to find what holds a router port. When the port
// is the default global router port, it also says how to move all projects
// off the defaults; that doesn't help with Mailpit, XHGui or project ports.
func portConflictHelp(err error) string {
	var b strings.Builder
	b.WriteString("To see which process holds the port and how to stop it, run this in the project directory:\n\n    ddev utility port-diagnose\n")
	var inUse routerPortInUseError
	if errors.As(err, &inUse) &&
		((inUse.port == nodeps.DdevDefaultRouterHTTPPort && globalconfig.DdevGlobalConfig.RouterHTTPPort == inUse.port) ||
			(inUse.port == nodeps.DdevDefaultRouterHTTPSPort && globalconfig.DdevGlobalConfig.RouterHTTPSPort == inUse.port)) {
		b.WriteString("\nOr use other ports for all projects, then start again:\n\n    ddev config global --router-http-port=8080 --router-https-port=8443\n")
	}
	fmt.Fprintf(&b, "\nMore troubleshooting suggestions at %s", versionconstants.DocsURL("users/usage/troubleshooting/#unable-listen"))
	return b.String()
}

// CheckRouterPorts checks whether Docker will be able to bind the ports the
// router will use, by connecting to each one and then trying to bind it on the
// router's host address. Returns an error if either check finds a port in use.
func CheckRouterPorts(activeApps []*DdevApp) error {
	routerContainer, _ := FindDdevRouter()
	var existingExposedPorts []string
	var err error
	if routerContainer != nil {
		existingExposedPorts, err = dockerutil.GetBoundHostPorts(routerContainer.ID)
		if err != nil {
			return err
		}
	}
	newRouterPorts := determineRouterPorts(activeApps)

	// Check if any of the new ports are already in use
	var portError error
	for _, port := range newRouterPorts {
		if nodeps.ArrayContainsString(existingExposedPorts, port) {
			continue
		}
		if isRouterPortInUse(port) {
			portError = routerPortInUseError{port: port}
			break
		}
	}

	// If we found a port conflict, check if it might be a security software false positive
	if portError != nil {
		// If all substitute ports appear active, it's likely security software interference.
		// Let Docker report any real conflicts.
		// See https://github.com/ddev/ddev/issues/7921
		freePortsAvailable := false
		for p := MinRouterSubstitutePort; p <= MaxRouterSubstitutePort; p++ {
			if !netutil.IsPortActive(fmt.Sprint(p)) {
				freePortsAvailable = true
				break
			}
		}
		if !freePortsAvailable {
			util.WarningOnce("Unable to check port availability")
			util.WarningOnce("Assuming ports are available, see https://ddev.com/s/port-conflict")
			return nil
		}
		// There are free ports available, so this is a real conflict
		return portError
	}

	return nil
}

// AllocateAvailablePortForRouter finds an available port in the local machine, in the range provided.
// Returns the port found, and a boolean that determines if the
// port is valid (true) or not (false), and the port is marked as allocated
func AllocateAvailablePortForRouter(start, upTo int) (int, bool) {
	// Get ports already bound by the router - these can be reused. Only
	// trust this when running: a container that failed to start (e.g. lost
	// a port-bind race) still reports the port it tried to bind in its stale HostConfig.
	var routerBoundPorts []string
	router, err := FindDdevRouter()
	if err == nil && router != nil && router.State == "running" {
		routerBoundPorts, _ = dockerutil.GetBoundHostPorts(router.ID)
	}
	monitorPort := traefikMonitorPort(router)

	for p := start; p <= upTo; p++ {
		portStr := fmt.Sprint(p)
		// The router binds this one too, but serves no projects on it
		if portStr == monitorPort {
			continue
		}
		// If we have already assigned this port in this session, continue looking
		if _, portAlreadyUsed := RouterSubstitutePortsAssigned[p]; portAlreadyUsed {
			continue
		}
		// If the port is already bound by the router, we can reuse it
		if nodeps.ArrayContainsString(routerBoundPorts, portStr) {
			util.Debug("AllocateAvailablePortForRouter: port %s is already bound by router, reusing it", portStr)
			RouterSubstitutePortsAssigned[p] = true
			return p, true
		}
		if isRouterSubstitutePortFree(p) {
			RouterSubstitutePortsAssigned[p] = true
			return p, true
		}
	}

	return 0, false
}

// isRouterSubstitutePortFree binds p on the router's host address where that
// shows what the engine will see, which also catches a port held by a socket
// that isn't listening. Otherwise it falls back to dialing.
func isRouterSubstitutePortFree(p int) bool {
	if !dockerutil.CanCheckHostPortsLocally() {
		return !netutil.IsPortActive(strconv.Itoa(p))
	}
	return netutil.IsHostPortFree(routerHostIP(), p)
}

// routerHostIP is the host address the router publishes its ports on.
func routerHostIP() string {
	if globalconfig.DdevGlobalConfig.RouterBindAllInterfaces {
		return "0.0.0.0"
	}
	hostIP, _ := dockerutil.GetDockerIP()
	return hostIP
}

// isRouterPortInUse reports whether port is taken on the address the router
// publishes it on. Dialing the Docker IP alone misses a socket that is bound
// but not listening and, with router_bind_all_interfaces, a listener on
// another local address. Either one makes Docker's bind fail.
func isRouterPortInUse(port string) bool {
	if netutil.IsPortActive(port) {
		return true
	}
	p, err := strconv.Atoi(port)
	if err != nil || !dockerutil.CanCheckHostPortsLocally() {
		return false
	}
	hostIP := routerHostIP()
	if inUse, checked := netutil.IsHostPortInUse(hostIP, p); checked {
		if inUse {
			util.Debug("isRouterPortInUse: %s:%s is held by another socket", hostIP, port)
		}
		return inUse
	}
	// Linux refuses a non-root bind of a privileged port, so look for a listener on any local address.
	if hostIP != "0.0.0.0" {
		return false
	}
	listening, _ := netutil.IsListeningOnAnyAddress(p)
	if listening {
		util.Debug("isRouterPortInUse: a local address listens on port %s", port)
	}
	return listening
}

// parseRouterPortSubstitutions parses a RouterPortSubstitutionsLabel value of
// the form "80=30000,443=30001" into a proposedPort → substitutePort map.
func parseRouterPortSubstitutions(labelValue string) map[string]string {
	subs := make(map[string]string)
	for pair := range strings.SplitSeq(labelValue, ",") {
		if proposed, substitute, found := strings.Cut(pair, "="); found && proposed != "" && substitute != "" {
			subs[proposed] = substitute
		}
	}
	return subs
}

// formatRouterPortSubstitutions is the inverse of parseRouterPortSubstitutions,
// producing a deterministic (sorted) label value.
func formatRouterPortSubstitutions(subs map[string]string) string {
	pairs := make([]string, 0, len(subs))
	for proposed, substitute := range subs {
		pairs = append(pairs, proposed+"="+substitute)
	}
	slices.Sort(pairs)
	return strings.Join(pairs, ",")
}

// knownRouterPortSubstitutions returns the substitutions recorded on the
// given router container's RouterPortSubstitutionsLabel, overlaid with any
// made by this process that the label may not have yet.
func knownRouterPortSubstitutions(router *container.Summary) map[string]string {
	subs := make(map[string]string)
	if router != nil {
		subs = parseRouterPortSubstitutions(router.Labels[RouterPortSubstitutionsLabel])
	}
	maps.Copy(subs, RouterPortSubstitutions)
	return subs
}

// TraefikMonitorPort returns the host port of the Traefik monitor, which is a
// substitute when traefik_monitor_port was busy as the router started.
func TraefikMonitorPort() string {
	router, _ := FindDdevRouter()
	return traefikMonitorPort(router)
}

func traefikMonitorPort(router *container.Summary) string {
	port := globalconfig.DdevGlobalConfig.TraefikMonitorPort
	if substitute, ok := knownRouterPortSubstitutions(router)[port]; ok {
		return substitute
	}
	return port
}

// assignTraefikMonitorPort returns the port for the Traefik monitor. It keeps
// the one the running router has bound. Otherwise, if another process holds
// traefik_monitor_port, such as another Docker engine's router, it records a
// substitute that no project uses, as Traefik can't serve both on one port.
func assignTraefikMonitorPort(router *container.Summary, boundPorts []string, routerPorts []string) string {
	if current := traefikMonitorPort(router); slices.Contains(boundPorts, current) {
		return current
	}
	configured := globalconfig.DdevGlobalConfig.TraefikMonitorPort
	delete(RouterPortSubstitutions, configured)
	if !isRouterPortInUse(configured) {
		return configured
	}
	for p := MinRouterSubstitutePort; p <= MaxRouterSubstitutePort; p++ {
		port := strconv.Itoa(p)
		if RouterSubstitutePortsAssigned[p] || slices.Contains(routerPorts, port) || !isRouterSubstitutePortFree(p) {
			continue
		}
		RouterSubstitutePortsAssigned[p] = true
		RouterPortSubstitutions[configured] = port
		output.UserOut.Printf("Port %s is not available, using %s instead, see %s", configured, port, "https://ddev.com/s/port-conflict")
		return port
	}
	return configured
}

// GetAvailableRouterPort gets a substitute port when the
// proposedPort is not available.
//
// The function returns a substitute port if the proposedPort is bound by a process
// in the host other than the running router.
//
// Returns the original proposedPort, the substitute port found,
// and a bool which is true if the proposedPort has been
// replaced with a substitutePort
func GetAvailableRouterPort(proposedPort string, minPort, maxPort int) (string, string, bool) {
	// If the proposedPort is empty, we don't need to do anything
	if proposedPort == "" {
		return proposedPort, "", false
	}
	// If the router is running, check if it's already handling the proposedPort,
	// regardless of health (e.g. a broken Traefik config shouldn't force an
	// substitute port). Same running-only caveat as AllocateAvailablePortForRouter.
	var routerPortsAlreadyBound []string
	r, err := FindDdevRouter()
	if r != nil && err == nil && r.State == "running" {
		util.Verbose("GetAvailableRouterPort(): Router exists, checking bound ports")
		// Check if the proposedPort is already being handled by the router.
		routerPortsAlreadyBound, err = dockerutil.GetBoundHostPorts(r.ID)
		if err != nil {
			util.Debug("GetAvailableRouterPort(): Error getting bound ports: %v", err)
			// Continue to port availability check below
		} else if nodeps.ArrayContainsString(routerPortsAlreadyBound, proposedPort) {
			// If the proposedPort is already bound by the router,
			// there's no need to go find a substitute port.
			util.Verbose("GetAvailableRouterPort(): proposedPort %s already bound on ddev-router, accepting it", proposedPort)
			return proposedPort, "", false
		}
	}

	// At this point, the router may or may not be running, but we
	// have not found it already having the proposedPort bound
	if !isRouterPortInUse(proposedPort) {
		// proposedPort looks free, but if it was previously substituted and the
		// running router still has that substitute port bound, keep using it -
		// otherwise the router would need an unnecessary recreation.
		if substitutePort, ok := knownRouterPortSubstitutions(r)[proposedPort]; ok && nodeps.ArrayContainsString(routerPortsAlreadyBound, substitutePort) {
			util.Debug("GetAvailableRouterPort(): proposedPort %s is available, but was previously substituted with substitutePort=%s, which ddev-router still has bound, keep using it", proposedPort, substitutePort)
			return proposedPort, substitutePort, true
		}
		// If the proposedPort is available (not active) for use, just have the router use it
		util.Verbose("GetAvailableRouterPort(): proposedPort %s is available, use proposedPort=%s", proposedPort, proposedPort)
		return proposedPort, "", false
	}

	substitutePort, ok := AllocateAvailablePortForRouter(minPort, maxPort)
	if !ok {
		// Unlikely, but this can happen if security software makes all ports appear active.
		util.Debug("GetAvailableRouterPort(): proposedPort %s is not available, no substitute ports in range %d-%d are available", proposedPort, minPort, maxPort)
		return proposedPort, "", false
	}

	util.Debug("GetAvailableRouterPort(): proposedPort %s is not available, substitutePort=%d is available, use it", proposedPort, substitutePort)

	substitutePortStr := strconv.Itoa(substitutePort)
	// Remember the substitution so it can be written to the router's
	// RouterPortSubstitutionsLabel when the router is (re)created.
	RouterPortSubstitutions[proposedPort] = substitutePortStr

	return proposedPort, substitutePortStr, true
}

// resolvedRouterPorts holds the router ports as the project configured them
// and as Start() resolved them from defaults, the global config, and substitutes.
type resolvedRouterPorts struct {
	configured     map[string]string
	resolved       map[string]string
	configuredWebX *WebExposedPort
	resolvedWebX   *WebExposedPort
}

// routerPortFields returns the router port fields that Start() resolves.
func (app *DdevApp) routerPortFields() map[string]*string {
	return map[string]*string{
		"router_http_port":   &app.RouterHTTPPort,
		"router_https_port":  &app.RouterHTTPSPort,
		"mailpit_http_port":  &app.MailpitHTTPPort,
		"mailpit_https_port": &app.MailpitHTTPSPort,
		"xhgui_http_port":    &app.XHGuiHTTPPort,
		"xhgui_https_port":   &app.XHGuiHTTPSPort,
	}
}

// routerPortValues returns the current values of the router port fields and
// a copy of the primary web_extra_exposed_ports entry, if there is one.
func (app *DdevApp) routerPortValues() (map[string]string, *WebExposedPort) {
	values := map[string]string{}
	for name, field := range app.routerPortFields() {
		values[name] = *field
	}
	var primary *WebExposedPort
	if len(app.WebExtraExposedPorts) > 0 {
		p := app.WebExtraExposedPorts[0]
		primary = &p
	}
	return values, primary
}

// restoreConfiguredRouterPorts puts back the configured value of each router
// port that still holds the value Start() resolved for it. A port changed
// since Start() keeps its new value.
func (app *DdevApp) restoreConfiguredRouterPorts() {
	r := app.resolvedRouterPorts
	if r == nil {
		return
	}
	for name, field := range app.routerPortFields() {
		if *field == r.resolved[name] {
			*field = r.configured[name]
		}
	}
	if r.configuredWebX != nil && r.resolvedWebX != nil && len(app.WebExtraExposedPorts) > 0 && app.WebExtraExposedPorts[0] == *r.resolvedWebX {
		// Clone so that restoring on a copy of app leaves the original's slice alone.
		app.WebExtraExposedPorts = slices.Clone(app.WebExtraExposedPorts)
		app.WebExtraExposedPorts[0].HTTPPort = r.configuredWebX.HTTPPort
		app.WebExtraExposedPorts[0].HTTPSPort = r.configuredWebX.HTTPSPort
	}
}

// resolveRouterPorts sets the router ports from the project, global, and
// default values, and lets substitute replace the ones that are busy. It starts
// from the configured ports, not from what an earlier call resolved, and
// records both so that writeConfig() can keep resolved ports out of config.yaml.
func (app *DdevApp) resolveRouterPorts(substitute func(ports []*string)) {
	app.restoreConfiguredRouterPorts()
	configured, configuredWebX := app.routerPortValues()

	app.RouterHTTPPort = app.GetPrimaryRouterHTTPPort()
	app.RouterHTTPSPort = app.GetPrimaryRouterHTTPSPort()
	app.MailpitHTTPPort = app.GetMailpitHTTPPort()
	app.MailpitHTTPSPort = app.GetMailpitHTTPSPort()
	app.XHGuiHTTPPort = app.GetXHGuiHTTPPort()
	app.XHGuiHTTPSPort = app.GetXHGuiHTTPSPort()

	AssignRouterPortsToGenericWebserverPorts(app)

	substitute([]*string{&app.RouterHTTPPort, &app.RouterHTTPSPort, &app.MailpitHTTPPort, &app.MailpitHTTPSPort, &app.XHGuiHTTPPort, &app.XHGuiHTTPSPort})

	SyncGenericWebserverPortsWithRouterPorts(app)

	resolved, resolvedWebX := app.routerPortValues()
	app.resolvedRouterPorts = &resolvedRouterPorts{
		configured:     configured,
		resolved:       resolved,
		configuredWebX: configuredWebX,
		resolvedWebX:   resolvedWebX,
	}
}

// GetSubstitutePortsIfNeeded replaces the provided ports with a substitute if they need it.
func GetSubstitutePortsIfNeeded(ports []*string, verbose bool) {
	for _, port := range ports {
		proposedPort, replacementPort, portChangeRequired := GetAvailableRouterPort(*port, MinRouterSubstitutePort, MaxRouterSubstitutePort)
		if portChangeRequired {
			*port = replacementPort
			if verbose {
				output.UserOut.Printf("Port %s is not available, using %s instead, see %s", proposedPort, replacementPort, "https://ddev.com/s/port-conflict")
			}
		}
	}
}

// AssignRouterPortsToGenericWebserverPorts assigns the router ports to the generic webserver.
// For generic webservers, the router ports come from WebExtraExposedPorts[0].
//
// IMPORTANT: This function assumes SortWebExtraExposedPorts was called by app.ReadConfig,
// which ensures the entry matching the configured router ports (80/443 by default) is at index 0.
// See SortWebExtraExposedPorts for the sorting logic.
func AssignRouterPortsToGenericWebserverPorts(app *DdevApp) {
	if app.WebserverType == nodeps.WebserverGeneric && len(app.WebExtraExposedPorts) > 0 {
		app.RouterHTTPPort = strconv.Itoa(app.WebExtraExposedPorts[0].HTTPPort)
		app.RouterHTTPSPort = strconv.Itoa(app.WebExtraExposedPorts[0].HTTPSPort)
	}
}

// SyncGenericWebserverPortsWithRouterPorts updates WebExtraExposedPorts[0] with substitute ports.
// When configured ports (e.g., 80/443) are busy, DDEV assigns substitute ports instead.
// This function syncs those substitute ports back to the primary WebExtraExposedPorts entry.
//
// IMPORTANT: This function assumes SortWebExtraExposedPorts was called by app.ReadConfig,
// which ensures the primary entry is at index 0. See SortWebExtraExposedPorts for details.
func SyncGenericWebserverPortsWithRouterPorts(app *DdevApp) {
	if app.WebserverType == nodeps.WebserverGeneric && len(app.WebExtraExposedPorts) > 0 {
		if httpPort, err := strconv.Atoi(app.GetPrimaryRouterHTTPPort()); err == nil {
			app.WebExtraExposedPorts[0].HTTPPort = httpPort
		}
		if httpsPort, err := strconv.Atoi(app.GetPrimaryRouterHTTPSPort()); err == nil {
			app.WebExtraExposedPorts[0].HTTPSPort = httpsPort
		}
	}
}

// SortWebExtraExposedPorts sorts WebExtraExposedPorts so the entry matching
// the configured router ports comes first (index 0).
//
// This is called by app.ReadConfig to ensure AssignRouterPortsToGenericWebserverPorts
// and SyncGenericWebserverPortsWithRouterPorts work correctly with WebExtraExposedPorts[0].
//
// Priority for matching: app.RouterHTTPPort -> global config -> defaults (80/443).
// Entries with full match (both HTTP and HTTPS) come before partial matches.
func SortWebExtraExposedPorts(app *DdevApp) {
	if len(app.WebExtraExposedPorts) <= 1 {
		return
	}
	// Priority: app config -> global config -> defaults
	preferredHTTP := app.RouterHTTPPort
	if preferredHTTP == "" {
		preferredHTTP = globalconfig.DdevGlobalConfig.RouterHTTPPort
	}
	if preferredHTTP == "" {
		preferredHTTP = nodeps.GetDefaultRouterHTTPPort()
	}
	preferredHTTPS := app.RouterHTTPSPort
	if preferredHTTPS == "" {
		preferredHTTPS = globalconfig.DdevGlobalConfig.RouterHTTPSPort
	}
	if preferredHTTPS == "" {
		preferredHTTPS = nodeps.GetDefaultRouterHTTPSPort()
	}
	httpPort, _ := strconv.Atoi(preferredHTTP)
	httpsPort, _ := strconv.Atoi(preferredHTTPS)

	// Sort ports so the best match for the requested HTTP/HTTPS ports comes first.
	// The order is stable, so ports with the same match quality keep their
	// original relative order.
	slices.SortStableFunc(app.WebExtraExposedPorts, func(a, b WebExposedPort) int {
		aMatch := 0
		bMatch := 0

		// Match scoring:
		// 2 = both HTTP and HTTPS ports match exactly
		// 1 = either HTTP or HTTPS port matches
		// 0 = no match at all
		if a.HTTPPort == httpPort && a.HTTPSPort == httpsPort {
			aMatch = 2
		} else if a.HTTPPort == httpPort || a.HTTPSPort == httpsPort {
			aMatch = 1
		}
		if b.HTTPPort == httpPort && b.HTTPSPort == httpsPort {
			bMatch = 2
		} else if b.HTTPPort == httpPort || b.HTTPSPort == httpsPort {
			bMatch = 1
		}
		// Sort in descending order so higher-quality matches appear first
		return bMatch - aMatch
	})
}
