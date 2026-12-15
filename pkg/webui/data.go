package webui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/moby/moby/client"
)

// ddevMu serializes reads of ddevapp, whose project list and environment
// are process-wide.
var ddevMu sync.Mutex

// projectSummary is a row of the project list.
type projectSummary struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Type    string `json:"type"`
	URL     string `json:"url,omitempty"`
	Mailpit string `json:"mailpit,omitempty"`
	AppRoot string `json:"approot"`
	// Up is IsUp(Status), so that the GUI app's tray need not know
	// DDEV's statuses.
	Up bool `json:"up"`
}

// IsUp is whether a project's containers run, healthy or not.
func IsUp(status string) bool {
	return status == ddevapp.SiteRunning || status == ddevapp.SiteUnhealthy || strings.HasPrefix(status, ddevapp.SiteStarting)
}

// status is what the status stream sends.
type status struct {
	Projects []projectSummary `json:"projects"`
	Router   string           `json:"router"`
	SSHAgent string           `json:"ssh_agent"`
	Jobs     []jobSummary     `json:"jobs"`
	// Error is set when Docker cannot be reached or the list cannot be read.
	Error string `json:"error,omitempty"`
	// Warning is set when ddev was replaced since the server started.
	Warning string `json:"warning,omitempty"`
	// Desktop is set when a desktop window, not a browser, shows the page.
	Desktop bool `json:"desktop,omitempty"`
	// Version is the version of this ddev, which the GUI app shows.
	Version string `json:"version"`
}

// loadStatus lists the projects the way `ddev list` does, with the router's
// health.
func loadStatus() status {
	ddevMu.Lock()
	defer ddevMu.Unlock()
	st := status{Projects: []projectSummary{}}
	if err := globalconfig.ReadProjectList(); err != nil {
		st.Error = err.Error()
		return st
	}
	if err := dockerReachable(); err != nil {
		st.Error = "Docker is not reachable: " + err.Error()
		st.Projects = registeredProjects()
		return st
	}
	defer dockerutil.CacheContainers()()
	apps, err := ddevapp.GetProjects(false)
	if err != nil {
		st.Error = err.Error()
		return st
	}
	routerUsed := false
	for _, app := range apps {
		p := projectSummary{Name: app.GetName(), Type: app.GetType(), AppRoot: app.GetAppRoot()}
		p.Status, _ = app.SiteStatus()
		p.Up = IsUp(p.Status)
		if p.Up {
			p.URL = app.GetPrimaryURL()
			p.Mailpit = "https://" + app.GetHostname() + ":" + app.GetMailpitHTTPSPort()
		}
		st.Projects = append(st.Projects, p)
		routerUsed = routerUsed || !ddevapp.IsRouterDisabled(app)
	}
	slices.SortFunc(st.Projects, func(a, b projectSummary) int { return strings.Compare(a.Name, b.Name) })
	st.Router = "disabled"
	if routerUsed {
		st.Router, _ = ddevapp.GetRouterStatus()
	}
	st.SSHAgent = "disabled"
	if !slices.Contains(globalconfig.DdevGlobalConfig.OmitContainersGlobal, ddevapp.SSHAuthName) {
		st.SSHAgent, _ = ddevapp.GetSSHAuthStatus()
	}
	return st
}

// statusUnknown is the status of a project while Docker cannot be reached.
const statusUnknown = "unknown"

// registeredProjects lists the registered projects without Docker, as
// `ddev list` does, so that they still show while Docker is down. Unlike
// GetProjects, it leaves a project whose directory is gone registered.
func registeredProjects() []projectSummary {
	out := []projectSummary{}
	for name, info := range globalconfig.GetGlobalProjectList() {
		p := projectSummary{Name: name, Status: statusUnknown, AppRoot: info.AppRoot}
		if app, err := ddevapp.NewApp(info.AppRoot, true); err == nil {
			p.Type = app.GetType()
		}
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b projectSummary) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// dockerTimeout bounds how long a status waits to learn whether Docker
// answers.
var dockerTimeout = 5 * time.Second

// dockerTimer starts dockerReachable's wait, after it has the check to wait
// on. Tests replace it to learn when that is.
var dockerTimer = time.After

// dockerCheck is the check that dockerReachable started and is waiting on.
var dockerCheck struct {
	sync.Mutex
	done chan struct{}
	err  error
}

// dockerReachable is whether Docker answers within dockerTimeout. A check
// that takes longer goes on in the background, and the next status waits
// on it again, so no two checks run at once. It is called with ddevMu held.
func dockerReachable() error {
	c := &dockerCheck
	c.Lock()
	if c.done == nil {
		dockerutil.RetryAfterError()
		done := make(chan struct{})
		c.done = done
		go func() {
			err := checkDocker()
			c.Lock()
			c.err, c.done = err, nil
			c.Unlock()
			close(done)
		}()
	}
	done := c.done
	c.Unlock()
	select {
	case <-done:
		c.Lock()
		defer c.Unlock()
		return c.err
	case <-dockerTimer(dockerTimeout):
		return fmt.Errorf("no answer from Docker in %s", dockerTimeout)
	}
}

// checkDocker is whether Docker answers now. GetDockerVersion alone keeps
// its first answer, so a Docker that stopped after it would still count as
// reachable.
var checkDocker = func() error {
	if _, err := dockerutil.GetDockerVersion(); err != nil {
		return err
	}
	ctx, apiClient, err := dockerutil.GetDockerClient()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err = apiClient.Ping(ctx, client.PingOptions{})
	return err
}

// addonInfo is an installed add-on.
type addonInfo struct {
	Name       string `json:"name"`
	Version    string `json:"version"`
	Repository string `json:"repository"`
}

// snapshotInfo is a snapshot `ddev snapshot restore` can restore.
type snapshotInfo struct {
	Name    string `json:"name"`
	Label   string `json:"label"`
	Path    string `json:"path"`
	Created string `json:"created"`
	Size    int64  `json:"size"`
}

// projectDetail is `ddev describe -j` with the add-ons and snapshots.
type projectDetail struct {
	Describe  map[string]any `json:"describe"`
	Addons    []addonInfo    `json:"addons"`
	Snapshots []snapshotInfo `json:"snapshots"`
	// Xdebug is "on" or "off" for a running project, and empty otherwise.
	Xdebug string `json:"xdebug,omitempty"`
}

// findApp returns the registered project called name.
func findApp(name string) (*ddevapp.DdevApp, error) {
	root, err := projectRoot(name)
	if err != nil {
		return nil, err
	}
	return ddevapp.NewApp(root, true)
}

// appRoot returns the directory of the registered project called name.
func appRoot(name string) (string, error) {
	ddevMu.Lock()
	defer ddevMu.Unlock()
	return projectRoot(name)
}

func projectRoot(name string) (string, error) {
	if err := globalconfig.ReadProjectList(); err != nil {
		return "", err
	}
	p := globalconfig.GetProject(name)
	if p == nil {
		return "", fmt.Errorf("no project named %q", name)
	}
	if _, err := os.Stat(p.AppRoot); errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("project directory no longer exists: %s", p.AppRoot)
	}
	return p.AppRoot, nil
}

func loadDetail(name string) (projectDetail, error) {
	ddevMu.Lock()
	defer ddevMu.Unlock()
	app, err := findApp(name)
	if err != nil {
		return projectDetail{}, err
	}
	if _, err := dockerutil.GetDockerVersion(); err != nil {
		return projectDetail{}, err
	}
	defer dockerutil.CacheContainers()()
	desc, err := app.Describe(false)
	if err != nil {
		return projectDetail{}, err
	}
	d := projectDetail{Describe: desc, Addons: []addonInfo{}, Snapshots: []snapshotInfo{}}
	for _, a := range ddevapp.GetInstalledAddons(app) {
		d.Addons = append(d.Addons, addonInfo{Name: a.Name, Version: a.Version, Repository: a.Repository})
	}
	// Snapshots are a hint here, so ones that cannot be read are left out.
	targets, _ := app.ListSnapshotRestoreTargets()
	for _, t := range targets {
		d.Snapshots = append(d.Snapshots, snapshotInfo{Name: t.Name, Label: cmp.Or(t.Label, t.Name), Path: t.Path, Created: t.Created.Format("2006-01-02 15:04"), Size: t.Size})
	}
	// `ddev xdebug status` would start a stopped project, so the web
	// container is asked directly.
	if s, _ := app.SiteStatus(); s == ddevapp.SiteRunning {
		d.Xdebug = "off"
		if out, _, err := app.Exec(&ddevapp.ExecOpts{Cmd: "xdebug status"}); err == nil && strings.Contains(out, "xdebug enabled") {
			d.Xdebug = "on"
		}
	}
	return d, nil
}
