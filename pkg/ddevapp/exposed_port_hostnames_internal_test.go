package ddevapp

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/nodeps"

	composeTypes "github.com/compose-spec/compose-go/v2/types"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"
)

// newExposedPortsApp returns an app with a config directory and the given
// config.yaml content.
func newExposedPortsApp(t *testing.T, config string) *DdevApp {
	setDevcontainerEnv(t, false, false)
	t.Cleanup(func() {
		_ = globalconfig.RemoveProjectInfo("ports")
	})
	projDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projDir, ".ddev"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(projDir, ".ddev", "config.yaml"), []byte("name: ports\ntype: php\nproject_tld: example.test\n"+config), 0644))
	app, err := NewApp(projDir, true)
	require.NoError(t, err)
	return app
}

func TestExposedPortHostnamesValidation(t *testing.T) {
	const entry = "web_extra_exposed_ports:\n  - name: storybook\n    container_port: 6006\n"
	const ports = "    http_port: 6007\n    https_port: 6006\n"
	const hostname = "    additional_hostnames: ['storybook.${DDEV_SITENAME}']\n"

	for name, tc := range map[string]struct{ config, expected string }{
		"ports only":         {entry + ports, ""},
		"hostname only":      {entry + hostname, ""},
		"fqdn only":          {entry + "    additional_fqdns: ['${DDEV_SITENAME}.example.com']\n", ""},
		"both":               {entry + ports + hostname, ""},
		"same name twice":    {entry + "    additional_hostnames: [a.ports, 'a.${DDEV_SITENAME}']\n", ""},
		"neither":            {entry, "needs 'http_port' and 'https_port', or 'additional_hostnames' or 'additional_fqdns'"},
		"one port":           {entry + "    https_port: 6006\n" + hostname, "invalid 'http_port: 0'"},
		"invalid hostname":   {entry + "    additional_hostnames: ['b@d']\n", "invalid hostname"},
		"unknown variable":   {entry + "    additional_hostnames: ['a.${FOO}']\n", "unsupported variable"},
		"project's hostname": {entry + "    additional_hostnames: ['${DDEV_SITENAME}']\n", "duplicate hostname 'ports.example.test'"},
		"project's additional hostname": {
			entry + hostname + "additional_hostnames: [storybook.ports]\n", "duplicate hostname 'storybook.ports.example.test'"},
		"another entry's hostname": {
			entry + hostname + "  - name: other\n    container_port: 7007\n" + hostname, "duplicate hostname 'storybook.ports.example.test'"},
	} {
		t.Run(name, func(t *testing.T) {
			err := newExposedPortsApp(t, tc.config).ValidateConfig()
			if tc.expected == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.expected)
			}
		})
	}

	// Without the router, nothing uses the hostnames
	app := newExposedPortsApp(t, entry+"    additional_hostnames: ['b@d']\n")
	app.OmitContainersGlobal = []string{globalconfig.DdevRouterContainer}
	require.NoError(t, app.ValidateConfig())
}

func TestExposedPortHostnamesRouting(t *testing.T) {
	app := newExposedPortsApp(t, `
additional_hostnames: [admin.ports]
web_extra_exposed_ports:
  - name: storybook
    container_port: 6006
    additional_hostnames: ["storybook.${DDEV_SITENAME}", "*.${DDEV_SITENAME}"]
  - name: vite
    container_port: 5173
    http_port: 5172
    https_port: 5173
    additional_fqdns: [vite.example.com]
`)
	require.NotContains(t, app.GetHostnames(), "storybook.ports.example.test")

	vhost, http, https := "ports.example.test,admin.ports.example.test", "80:80,5172:5173", "443:80,5173:5173"
	app.ComposeYaml = &composeTypes.Project{Services: composeTypes.Services{
		"web": {Environment: composeTypes.MappingWithEquals{"VIRTUAL_HOST": &vhost, "HTTP_EXPOSE": &http, "HTTPS_EXPOSE": &https}},
	}}

	table, hostnames, err := detectAppRouting(app)
	require.NoError(t, err)
	require.Subset(t, hostnames, []string{"ports.example.test", "storybook.ports.example.test", "*.ports.example.test", "vite.example.com"})

	routes := map[string]TraefikRouting{}
	for _, r := range table {
		if r.Priority == 0 {
			require.NotContains(t, r.ExternalHostnames, "storybook.ports.example.test")
			continue
		}
		require.Len(t, r.ExternalHostnames, 1)
		if r.HTTPS {
			require.Equal(t, "443", r.ExternalPort)
			routes[r.ExternalHostnames[0]] = r
		} else {
			require.Equal(t, "80", r.ExternalPort)
		}
	}
	require.Len(t, routes, 3)
	exact, wildcard := routes["storybook.ports.example.test"], routes["*.ports.example.test"]
	require.Equal(t, "6006", exact.Service.InternalServicePort)
	require.Equal(t, "5173", routes["vite.example.com"].Service.InternalServicePort)
	require.Equal(t, exposedHostnamePriority, exact.Priority)
	// Above the router's fallback, below the rule length of any other route
	require.Equal(t, 2, wildcard.Priority)

	if globalconfig.GetCAROOT() == "" {
		t.Skip("mkcert is not set up, not checking the generated files")
	}
	type traefikConfig struct {
		HTTP struct {
			Routers  map[string]map[string]any `yaml:"routers"`
			Services map[string]any            `yaml:"services"`
		} `yaml:"http"`
	}
	generate := func() (parsed traefikConfig, content string) {
		require.NoError(t, configureTraefikForApp(app))
		b, err := os.ReadFile(app.GetConfigPath("traefik/config/ports.yaml"))
		require.NoError(t, err)
		require.NoError(t, yaml.Unmarshal(b, &parsed), string(b))
		return parsed, string(b)
	}
	parsed, content := generate()
	require.Len(t, parsed.HTTP.Routers, len(table), "router names must be unique")
	require.Contains(t, parsed.HTTP.Services, "ports-web-6006")
	if !globalconfig.DdevGlobalConfig.UseLetsEncrypt {
		require.Contains(t, content, "HostRegexp(`^[a-zA-Z0-9-]+\\.ports\\.example\\.test$`)")
	}

	// The Codespaces middleware rewrites Host to the main site
	setDevcontainerEnv(t, true, true)
	app.ExternalURLTemplate = "https://{{port}}.example.com"
	parsed, _ = generate()
	require.Contains(t, parsed.HTTP.Routers["ports-web-80-http"], "middlewares")
	require.NotContains(t, parsed.HTTP.Routers["ports-web-6006-hostname-1-http"], "middlewares")
	require.Contains(t, parsed.HTTP.Routers, "ports-web-6006-hostname-1-http")
}

func TestExposedPortHostnamesCompose(t *testing.T) {
	app := newExposedPortsApp(t, `
webserver_type: generic
web_extra_exposed_ports:
  - name: storybook
    container_port: 6006
    additional_hostnames: ["storybook.${DDEV_SITENAME}"]
  - name: node
    container_port: 3000
    http_port: 80
    https_port: 443
`)
	require.Equal(t, "node", app.WebExtraExposedPorts[0].Name, "an entry without ports can't be the primary app")
	app.resolveRouterPorts(func([]*string) {})
	require.Equal(t, "80", app.RouterHTTPPort)

	contents, err := app.RenderComposeYAML()
	require.NoError(t, err)
	require.NotContains(t, contents, "0:6006")
	require.Contains(t, contents, "- 6006")

	// Only an entry without ports: the hostname still needs the router's ports
	app.WebExtraExposedPorts = app.WebExtraExposedPorts[1:]
	app.RouterHTTPPort, app.RouterHTTPSPort, app.resolvedRouterPorts = "", "", nil
	app.resolveRouterPorts(func([]*string) {})
	require.Equal(t, "80", app.RouterHTTPPort)
	require.Zero(t, app.WebExtraExposedPorts[0].HTTPPort)
	app.ComposeYaml = &composeTypes.Project{Services: composeTypes.Services{}}
	require.ElementsMatch(t, []string{"80", "443"}, getConfigBasedRouterPorts([]*DdevApp{app}))

	require.NoError(t, app.WriteConfig())
	written, err := os.ReadFile(app.GetConfigPath("config.yaml"))
	require.NoError(t, err)
	require.NotContains(t, string(written), "http_port: 0")
	require.Contains(t, string(written), "storybook.${DDEV_SITENAME}")
}

func TestExposedPortHostnamesURLs(t *testing.T) {
	app := newExposedPortsApp(t, `
web_extra_exposed_ports:
  - name: storybook
    container_port: 6006
    additional_hostnames: ["storybook.${DDEV_SITENAME}"]
  - name: vite
    container_port: 5173
    http_port: 5172
    https_port: 5173
    additional_fqdns: [vite.example.com]
`)
	scheme, port := "https", "5173"
	if app.CanUseHTTPOnly() {
		scheme, port = "http", "5172"
	}
	require.Equal(t, []WebExtraExposedURL{
		{Name: "vite", URL: scheme + "://ports.example.test:" + port, ContainerPort: 5173},
		{Name: "vite", URL: scheme + "://vite.example.com", ContainerPort: 5173},
		{Name: "storybook", URL: scheme + "://storybook.ports.example.test", ContainerPort: 6006},
	}, app.GetWebExtraExposedURLs())

	// Analytics must not receive hostnames
	require.Equal(t, `{"Name":"vite","WebContainerPort":5173,"HTTPPort":5172,"HTTPSPort":5173}`, webExtraExposedPortsDetails(app)[0])

	app.ExternalURLTemplate = "https://{{port}}.example.com"
	require.NotContains(t, app.GetExternalURLMap(), "0")
	app.WebserverType = nodeps.WebserverGeneric
	app.WebExtraExposedPorts = app.WebExtraExposedPorts[1:]
	require.Equal(t, scheme+"://storybook.ports.example.test", app.GetWebExtraExposedURLs()[0].URL)
	require.Zero(t, app.WebExtraExposedPorts[0].HTTPPort)
}
