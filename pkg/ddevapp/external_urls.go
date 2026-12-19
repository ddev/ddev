package ddevapp

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/ddev/ddev/pkg/netutil"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/util"
	"github.com/moby/moby/api/types/container"
)

// externalURLPortPlaceholder is replaced by a router HTTP port in external_url_template.
const externalURLPortPlaceholder = "{{port}}"

// HasExternalURLs reports whether the project maps router ports to external URLs,
// as in a cloud workspace whose proxy forwards each port under its own hostname.
func (app *DdevApp) HasExternalURLs() bool {
	return app.externalURLTemplate() != "" || len(app.ExternalURLs) > 0
}

// externalURLTemplate returns external_url_template, or when it is unset the
// template for the environment: Codespaces forwards each port under its own
// HTTPS hostname, and other devcontainers forward each port to localhost.
func (app *DdevApp) externalURLTemplate() string {
	switch {
	case app.ExternalURLTemplate != "":
		return app.ExternalURLTemplate
	case nodeps.IsCodespaces():
		name := nodeps.GetCodespacesEnv("CODESPACE_NAME")
		domain := nodeps.GetCodespacesEnv("GITHUB_CODESPACES_PORT_FORWARDING_DOMAIN")
		if name == "" || domain == "" {
			return ""
		}
		return fmt.Sprintf("https://%s-%s.%s", name, externalURLPortPlaceholder, domain)
	case nodeps.IsDevcontainer():
		return "http://localhost:" + externalURLPortPlaceholder
	}
	return ""
}

// GetExternalURL returns the URL a browser outside the workspace uses to reach
// the given router HTTP port, or "" when none is configured.
// An external_urls entry for the port wins over external_url_template.
func (app *DdevApp) GetExternalURL(routerHTTPPort string) string {
	if routerHTTPPort == "" || routerHTTPPort == "0" {
		return ""
	}
	if u := app.ExternalURLs[routerHTTPPort]; u != "" {
		return u
	}
	t := app.externalURLTemplate()
	if t == "" {
		return ""
	}
	u := strings.ReplaceAll(t, externalURLPortPlaceholder, routerHTTPPort)
	if app.ExternalURLTemplate == "" {
		// Drop a default port such as the :80 of http://localhost:80.
		u = netutil.NormalizeURL(u)
	}
	return u
}

// GetPrimaryExternalURL returns the external URL of the primary web app, or "".
func (app *DdevApp) GetPrimaryExternalURL() string {
	var webContainer *container.Summary
	if app.HasExternalURLs() && IsRouterDisabled(app) {
		webContainer, _ = app.FindContainerByType("web")
	}
	return app.getPrimaryExternalURL(webContainer)
}

func (app *DdevApp) getPrimaryExternalURL(webContainer *container.Summary) string {
	if !app.HasExternalURLs() {
		return ""
	}
	if IsRouterDisabled(app) {
		port, err := app.webContainerDirectHTTPPort(webContainer)
		if err != nil {
			return app.GetExternalURL(app.HostWebserverPort)
		}
		return app.GetExternalURL(strconv.Itoa(port))
	}
	return app.GetExternalURL(app.GetPrimaryRouterHTTPPort())
}

// GetMailpitExternalURL returns the external URL of Mailpit, or "".
// Without the router, Mailpit is published on host_mailpit_port.
func (app *DdevApp) GetMailpitExternalURL() string {
	if IsRouterDisabled(app) {
		return app.GetExternalURL(app.HostMailpitPort)
	}
	return app.GetExternalURL(app.GetMailpitHTTPPort())
}

// GetXHGuiExternalURL returns the external URL of XHGui, or "".
// Without the router, XHGui is published on host_xhgui_port.
func (app *DdevApp) GetXHGuiExternalURL() string {
	if IsRouterDisabled(app) {
		return app.GetExternalURL(app.HostXHGuiPort)
	}
	return app.GetExternalURL(app.GetXHGuiHTTPPort())
}

// GetPrimaryDisplayURL returns the URL to show a person for the project:
// the external URL when one is configured, otherwise the primary URL.
// Code that runs inside the workspace or containers should keep GetPrimaryURL.
func (app *DdevApp) GetPrimaryDisplayURL() string {
	if u := app.GetPrimaryExternalURL(); u != "" {
		return u
	}
	return app.GetPrimaryURL()
}

// GetExternalURLMap maps every router port the project uses, HTTP and HTTPS,
// to its external URL, plus every external_urls entry. An HTTPS port maps to
// the URL of its paired HTTP port, because the external proxy terminates TLS.
// Without the router, it maps the host ports of the web server, Mailpit and XHGui.
func (app *DdevApp) GetExternalURLMap() map[string]string {
	m := map[string]string{}
	if !app.HasExternalURLs() {
		return m
	}
	add := func(httpPort, httpsPort string) {
		u := app.GetExternalURL(httpPort)
		if u == "" {
			return
		}
		m[httpPort] = u
		if _, ok := m[httpsPort]; !ok && httpsPort != "" && httpsPort != "0" {
			m[httpsPort] = u
		}
	}
	if IsRouterDisabled(app) {
		if port, err := app.GetWebContainerDirectHTTPPort(); err == nil {
			add(strconv.Itoa(port), "")
		}
		add(app.HostMailpitPort, "")
		add(app.HostXHGuiPort, "")
	} else {
		add(app.GetPrimaryRouterHTTPPort(), app.GetPrimaryRouterHTTPSPort())
		add(app.GetMailpitHTTPPort(), app.GetMailpitHTTPSPort())
		add(app.GetXHGuiHTTPPort(), app.GetXHGuiHTTPSPort())
		for _, p := range app.WebExtraExposedPorts {
			add(strconv.Itoa(p.HTTPPort), strconv.Itoa(p.HTTPSPort))
		}
		if app.ComposeYaml != nil {
			for name := range app.ComposeYaml.Services {
				for _, pair := range app.serviceRouterPorts(name) {
					add(pair[0], pair[1])
				}
			}
		}
	}
	for port, u := range app.ExternalURLs {
		if _, ok := m[port]; !ok {
			m[port] = u
		}
	}
	return m
}

// serviceExternalURL returns the external URL for the first HTTP_EXPOSE port
// of a compose service, the same port describe shows its router URL for.
// Without the router, only web and XHGui, which have their own host ports, have one.
func (app *DdevApp) serviceExternalURL(serviceName string) string {
	switch {
	case serviceName == "web":
		return app.GetPrimaryExternalURL()
	case serviceName == "xhgui" && IsRouterDisabled(app):
		return app.GetXHGuiExternalURL()
	}
	pairs := app.serviceRouterPorts(serviceName)
	if len(pairs) == 0 || IsRouterDisabled(app) {
		return ""
	}
	return app.GetExternalURL(pairs[0][0])
}

// serviceRouterPorts returns the [HTTP, HTTPS] router port pairs a compose service
// declares in HTTP_EXPOSE, paired with HTTPS_EXPOSE by container port.
func (app *DdevApp) serviceRouterPorts(serviceName string) [][2]string {
	if app.ComposeYaml == nil {
		return nil
	}
	svc, ok := app.ComposeYaml.Services[serviceName]
	if !ok {
		return nil
	}
	env := func(name string) string {
		if v, ok := svc.Environment[name]; ok && v != nil {
			return *v
		}
		return ""
	}
	httpsExpose := env("HTTPS_EXPOSE")
	var pairs [][2]string
	for mapping := range strings.SplitSeq(env("HTTP_EXPOSE"), ",") {
		parts := strings.Split(strings.TrimSpace(mapping), ":")
		if len(parts) != 2 || parts[0] == "" {
			continue
		}
		pairs = append(pairs, [2]string{parts[0], app.TargetPortFromExposeVariable(httpsExpose, parts[1])})
	}
	return pairs
}

// validateExternalURLs checks external_url_template and external_urls.
func (app *DdevApp) validateExternalURLs() error {
	isHTTP := func(u string) bool {
		return strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")
	}
	if t := app.ExternalURLTemplate; t != "" {
		if !isHTTP(t) || !strings.Contains(t, externalURLPortPlaceholder) {
			return fmt.Errorf("external_url_template %q must start with http:// or https:// and contain %s", t, externalURLPortPlaceholder)
		}
	}
	for port, u := range app.ExternalURLs {
		if _, err := strconv.Atoi(port); err != nil {
			return fmt.Errorf("external_urls key %q must be a router port number", port)
		}
		if !isHTTP(u) {
			return fmt.Errorf("external_urls value %q for port %s must start with http:// or https://", u, port)
		}
	}
	return nil
}

// forwardedHosts maps each router HTTP port to the hostname Codespaces forwards
// it under. Codespaces sends Host: localhost:<port>, so the router rewrites Host
// and the X-Forwarded-* headers to what the browser used, and apps build working URLs.
func (app *DdevApp) forwardedHosts(routingTable []TraefikRouting) map[string]string {
	hosts := map[string]string{}
	if !nodeps.IsCodespaces() {
		return hosts
	}
	for _, r := range routingTable {
		if r.HTTPS {
			continue
		}
		u, err := url.Parse(app.GetExternalURL(r.ExternalPort))
		if err != nil || u.Scheme != "https" || u.Host == "" {
			continue
		}
		hosts[r.ExternalPort] = u.Host
	}
	return hosts
}

// warnLocalhostRouteConflict warns when another running project already routes
// localhost on this project's router HTTP port. In a devcontainer every
// project routes localhost, so only one of them can answer on each port.
func (app *DdevApp) warnLocalhostRouteConflict() {
	port := app.GetPrimaryRouterHTTPPort()
	for _, other := range GetActiveProjects() {
		if other.Name == app.Name || other.GetPrimaryRouterHTTPPort() != port {
			continue
		}
		util.Warning("Project '%s' is already running on router port %s, which this environment forwards as one URL. Run 'ddev stop %s' first, or give this project its own router_http_port, mailpit_http_port, xhgui_http_port and host_db_port.", other.Name, port, other.Name)
	}
}
