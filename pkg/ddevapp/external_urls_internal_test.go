package ddevapp

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ddev/ddev/pkg/nodeps"

	composeTypes "github.com/compose-spec/compose-go/v2/types"
	"github.com/stretchr/testify/require"
)

// setDevcontainerEnv makes nodeps.IsCodespaces and nodeps.IsDevcontainer
// report the given environment, whatever the machine running the test is.
func setDevcontainerEnv(t *testing.T, codespaces, devcontainer bool) {
	t.Setenv("CODESPACES", "")
	t.Setenv("IN_DEVCONTAINER", "")
	t.Setenv("DDEV_PRETEND_CODESPACES", map[bool]string{true: "true"}[codespaces])
	t.Setenv("DDEV_PRETEND_DEVCONTAINER", map[bool]string{true: "true"}[devcontainer])
}

func TestGetExternalURL(t *testing.T) {
	setDevcontainerEnv(t, false, false)
	app := &DdevApp{}
	require.False(t, app.HasExternalURLs())
	require.Empty(t, app.GetExternalURL("8080"))
	require.Empty(t, app.GetPrimaryExternalURL())

	app.ExternalURLTemplate = "https://{{port}}--main--ws--me.example.com"
	app.ExternalURLs = map[string]string{"8080": "https://proj--ws--me.example.com"}
	require.True(t, app.HasExternalURLs())
	require.Equal(t, "https://8036--main--ws--me.example.com", app.GetExternalURL("8036"))
	require.Equal(t, "https://proj--ws--me.example.com", app.GetExternalURL("8080"))
	require.Empty(t, app.GetExternalURL(""))
	require.Empty(t, app.GetExternalURL("0"))

	app.ExternalURLTemplate = ""
	require.Empty(t, app.GetExternalURL("8036"))
}

func TestGetExternalURLMap(t *testing.T) {
	setDevcontainerEnv(t, false, false)
	httpExpose := "8036:80"
	httpsExpose := "8037:80"
	app := &DdevApp{
		Name:                 "exturls",
		RouterHTTPPort:       "8080",
		RouterHTTPSPort:      "8443",
		MailpitHTTPPort:      "8025",
		MailpitHTTPSPort:     "8026",
		XHGuiHTTPPort:        "8143",
		XHGuiHTTPSPort:       "8142",
		WebExtraExposedPorts: []WebExposedPort{{Name: "vite", WebContainerPort: 5173, HTTPPort: 5172, HTTPSPort: 5173}},
		ExternalURLTemplate:  "https://{{port}}--main--ws--me.example.com",
		ExternalURLs:         map[string]string{"8080": "https://exturls--ws--me.example.com"},
		ComposeYaml: &composeTypes.Project{Services: composeTypes.Services{
			"phpmyadmin": {Name: "phpmyadmin", Environment: composeTypes.MappingWithEquals{
				"HTTP_EXPOSE":  &httpExpose,
				"HTTPS_EXPOSE": &httpsExpose,
			}},
		}},
	}
	m := app.GetExternalURLMap()
	require.Equal(t, "https://exturls--ws--me.example.com", m["8080"])
	require.Equal(t, "https://exturls--ws--me.example.com", m["8443"])
	require.Equal(t, "https://8025--main--ws--me.example.com", m["8026"])
	require.Equal(t, "https://5172--main--ws--me.example.com", m["5173"])
	require.Equal(t, "https://8036--main--ws--me.example.com", m["8037"])
	require.Equal(t, "https://8036--main--ws--me.example.com", app.serviceExternalURL("phpmyadmin"))
	require.Equal(t, "https://exturls--ws--me.example.com", app.serviceExternalURL("web"))
	require.Equal(t, "https://exturls--ws--me.example.com", app.GetPrimaryDisplayURL())
	require.Equal(t, "https://8025--main--ws--me.example.com", app.GetMailpitExternalURL())
	require.Equal(t, "https://8143--main--ws--me.example.com", app.GetXHGuiURL())
}

func TestGetExternalURLMapRouterDisabled(t *testing.T) {
	app := &DdevApp{
		Name:            "exturls",
		OmitContainers:  []string{"ddev-router"},
		HostMailpitPort: "18025",
		HostXHGuiPort:   "18143",
		ExternalURLs: map[string]string{
			"18080": "https://drupal-site--ws--me.example.com",
			"18025": "https://mailpit--ws--me.example.com",
		},
	}
	require.True(t, IsRouterDisabled(app))
	m := app.GetExternalURLMap()
	require.Equal(t, app.ExternalURLs, m)
	require.Equal(t, "https://mailpit--ws--me.example.com", app.GetMailpitExternalURL())
	require.Empty(t, app.GetXHGuiExternalURL())
	require.Empty(t, app.serviceExternalURL("xhgui"))

	app.ExternalURLTemplate = "https://{{port}}--main--ws--me.example.com"
	require.Equal(t, "https://18143--main--ws--me.example.com", app.GetExternalURLMap()["18143"])
	require.Equal(t, "https://18143--main--ws--me.example.com", app.GetXHGuiURL())
	require.Equal(t, "https://18143--main--ws--me.example.com", app.serviceExternalURL("xhgui"))
}

func TestValidateExternalURLs(t *testing.T) {
	for _, tc := range []struct {
		template string
		urls     map[string]string
		ok       bool
	}{
		{"", nil, true},
		{"https://{{port}}--main.example.com", map[string]string{"8080": "https://a.example.com"}, true},
		{"https://main.example.com", nil, false},
		{"{{port}}.example.com", nil, false},
		{"", map[string]string{"web": "https://a.example.com"}, false},
		{"", map[string]string{"8080": "a.example.com"}, false},
	} {
		app := &DdevApp{ExternalURLTemplate: tc.template, ExternalURLs: tc.urls}
		err := app.validateExternalURLs()
		if tc.ok {
			require.NoError(t, err, tc)
		} else {
			require.Error(t, err, tc)
		}
	}
}

func TestDevcontainerExternalURLs(t *testing.T) {
	t.Setenv("CODESPACE_NAME", "")
	t.Setenv("GITHUB_CODESPACES_PORT_FORWARDING_DOMAIN", "")
	origEnvFile := nodeps.CodespacesEnvFile
	t.Cleanup(func() { nodeps.CodespacesEnvFile = origEnvFile })
	nodeps.CodespacesEnvFile = filepath.Join(t.TempDir(), ".env")
	require.NoError(t, os.WriteFile(nodeps.CodespacesEnvFile, []byte("CODESPACE_NAME=cs-abc\r\nGITHUB_CODESPACES_PORT_FORWARDING_DOMAIN=app.github.dev\n"), 0644))

	app := &DdevApp{Name: "csproj", RouterHTTPPort: "8080", RouterHTTPSPort: "8443"}
	routes := []TraefikRouting{{ExternalPort: "8080"}, {ExternalPort: "8443", HTTPS: true}, {ExternalPort: "8025"}}

	setDevcontainerEnv(t, true, true)
	require.Equal(t, "https://cs-abc-8080.app.github.dev", app.GetPrimaryExternalURL())
	require.Equal(t, "https://cs-abc-8080.app.github.dev", app.GetPrimaryURL())
	require.Equal(t, "https://cs-abc-8025.app.github.dev", app.GetExternalURL("8025"))
	require.Equal(t, map[string]string{"8080": "cs-abc-8080.app.github.dev", "8025": "cs-abc-8025.app.github.dev"}, app.forwardedHosts(routes))
	require.Contains(t, app.GetHostnames(), "localhost")
	app.OmitContainers = []string{"ddev-router"}
	app.HostWebserverPort = "80"
	require.Equal(t, "https://cs-abc-80.app.github.dev", app.GetPrimaryURL())
	app.OmitContainers = nil

	app.ExternalURLTemplate = "https://{{port}}.example.com"
	require.Equal(t, "https://8080.example.com", app.GetPrimaryExternalURL())
	app.ExternalURLTemplate = ""

	setDevcontainerEnv(t, false, true)
	require.Equal(t, "http://localhost:8080", app.GetPrimaryExternalURL())
	require.Equal(t, "http://localhost:8025", app.GetExternalURL("8025"))
	require.Equal(t, "http://localhost", app.GetExternalURL("80"))
	require.Empty(t, app.forwardedHosts(routes))
	require.Contains(t, app.GetHostnames(), "localhost")

	setDevcontainerEnv(t, false, false)
	require.Empty(t, app.GetPrimaryExternalURL())
	require.NotContains(t, app.GetHostnames(), "localhost")
}

func TestGetWebExtraExposedURLs(t *testing.T) {
	setDevcontainerEnv(t, false, false)
	app := &DdevApp{
		Name:          "extraurls",
		WebserverType: nodeps.WebserverNginxFPM,
		WebExtraExposedPorts: []WebExposedPort{
			{Name: "astro-dev", WebContainerPort: 4321, HTTPPort: 4320, HTTPSPort: 4321},
			{Name: "vite", WebContainerPort: 5173, HTTPPort: 5172, HTTPSPort: 5173},
		},
	}
	astro, vite := "https://"+app.GetHostname()+":4321", "https://"+app.GetHostname()+":5173"
	if app.CanUseHTTPOnly() {
		astro, vite = "http://"+app.GetHostname()+":4320", "http://"+app.GetHostname()+":5172"
	}
	require.Equal(t, []WebExtraExposedURL{
		{Name: "astro-dev", URL: astro, ContainerPort: 4321},
		{Name: "vite", URL: vite, ContainerPort: 5173},
	}, app.GetWebExtraExposedURLs())

	app.ExternalURLTemplate = "https://{{port}}--main--ws--me.example.com"
	require.Equal(t, "https://4320--main--ws--me.example.com", app.GetWebExtraExposedURLs()[0].URL)

	app.WebExtraExposedPorts = nil
	require.Empty(t, app.GetWebExtraExposedURLs())
}
