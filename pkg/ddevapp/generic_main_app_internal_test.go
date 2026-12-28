package ddevapp

import (
	"testing"

	"github.com/ddev/ddev/pkg/nodeps"

	composeTypes "github.com/compose-spec/compose-go/v2/types"
	"github.com/stretchr/testify/require"
)

const genericMainApp = "webserver_type: generic\nweb_extra_exposed_ports:\n  - name: node\n    container_port: 3000\n"

func TestGenericMainAppValidation(t *testing.T) {
	setGlobalRouterPorts(t, "80", "443", "", "", "", "")
	const other = "  - name: other\n    container_port: 4000\n"

	for name, tc := range map[string]struct{ config, expected string }{
		"alone":                        {"", ""},
		"next to ports":                {other + "    http_port: 3999\n    https_port: 4000\n", ""},
		"next to a hostname":           {other + "    additional_hostnames: [other]\n", ""},
		"80 and 443 are free":          {other + "    http_port: 80\n    https_port: 443\nrouter_http_port: 8080\nrouter_https_port: 8443\n", ""},
		"two main apps":                {other, "router port 80 for both 'name: node' and 'name: other'"},
		"same router ports":            {other + "    http_port: 80\n    https_port: 443\n", "router port 80 for both 'name: node' and 'name: other'"},
		"same router port, other type": {other + "    http_port: 443\n    https_port: 4000\n", "router port 443 for both"},
		"same project router port":     {other + "    http_port: 3999\n    https_port: 8443\nrouter_https_port: 8443\n", "router port 8443 for both"},
		"same port for HTTP and HTTPS": {"router_http_port: 8443\nrouter_https_port: 8443\n", ""},
		"only one port":                {other + "    http_port: 3999\n", "invalid 'https_port: 0'"},
	} {
		t.Run(name, func(t *testing.T) {
			err := newExposedPortsApp(t, genericMainApp+tc.config).ValidateConfig()
			if tc.expected == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.expected)
			}
		})
	}

	// The last start used other router ports than the config has now
	app := newExposedPortsApp(t, genericMainApp+other+"    http_port: 80\n    https_port: 443\n")
	port := "8080"
	app.ComposeYaml = &composeTypes.Project{Services: composeTypes.Services{
		"web": {Environment: composeTypes.MappingWithEquals{"DDEV_ROUTER_HTTP_PORT": &port, "DDEV_ROUTER_HTTPS_PORT": &port}},
	}}
	require.ErrorContains(t, app.ValidateConfig(), "router port 80 for both")

	// The same entry means nothing to the other web servers
	app = newExposedPortsApp(t, genericMainApp)
	app.WebserverType = nodeps.WebserverNginxFPM
	require.ErrorContains(t, app.ValidateConfig(), "needs 'http_port' and 'https_port'")
}

func TestGenericMainAppPorts(t *testing.T) {
	const others = `  - name: storybook
    container_port: 6006
    additional_hostnames: ["storybook.${DDEV_SITENAME}"]
  - name: api
    container_port: 4000
    http_port: 80
    https_port: 443
`
	for name, tc := range map[string]struct {
		config      string
		substitutes map[string]string
		http, https string
	}{
		"global ports":     {"", nil, "8080", "8443"},
		"project ports":    {"router_http_port: 9080\nrouter_https_port: 9443\n", nil, "9080", "9443"},
		"substitute ports": {"", map[string]string{"8080": "33000", "8443": "33001"}, "33000", "33001"},
	} {
		t.Run(name, func(t *testing.T) {
			setGlobalRouterPorts(t, "8080", "8443", "", "", "", "")
			app := newExposedPortsApp(t, genericMainApp+others+tc.config)
			require.Equal(t, "node", app.WebExtraExposedPorts[0].Name)

			resolvePortsLikeStart(app, tc.substitutes)
			require.Equal(t, tc.http, app.GetPrimaryRouterHTTPPort())

			contents, err := app.RenderComposeYAML()
			require.NoError(t, err)
			require.Contains(t, contents, ","+tc.http+":3000,80:4000\n")
			require.Contains(t, contents, ","+tc.https+":3000,443:4000\n")

			scheme, port := "https", tc.https
			if app.CanUseHTTPOnly() {
				scheme, port = "http", tc.http
			}
			urls := app.GetWebExtraExposedURLs()
			require.Equal(t, WebExtraExposedURL{Name: "node", URL: scheme + "://ports.example.test:" + port, ContainerPort: 3000}, urls[0])
			require.Len(t, urls, 3)
			app.ExternalURLTemplate = "https://{{port}}.example.com"
			require.Equal(t, "https://"+tc.http+".example.com", app.GetWebExtraExposedURLs()[0].URL)

			require.NoError(t, app.WriteConfig())
			written, err := NewApp(app.AppRoot, false)
			require.NoError(t, err)
			require.Equal(t, app.WebExtraExposedPorts, written.WebExtraExposedPorts)
			require.False(t, written.WebExtraExposedPorts[0].HasRouterPorts())
		})
	}
}
