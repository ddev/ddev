package ddevapp

import (
	"net"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/netutil"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"
)

// resolvePortsLikeStart resolves the router ports as start() does, with
// substitutes standing in for ports that are busy.
func resolvePortsLikeStart(app *DdevApp, substitutes map[string]string) {
	app.resolveRouterPorts(func(ports []*string) {
		for _, port := range ports {
			if s, ok := substitutes[*port]; ok {
				*port = s
			}
		}
	})
}

// readWrittenConfig returns config.yaml as a generic map.
func readWrittenConfig(t *testing.T, app *DdevApp) map[string]any {
	t.Helper()
	content, err := os.ReadFile(app.ConfigPath)
	require.NoError(t, err)
	config := map[string]any{}
	require.NoError(t, yaml.Unmarshal(content, &config))
	return config
}

func newRouterPortsTestApp(t *testing.T) *DdevApp {
	t.Helper()
	projectName := strings.ToLower(t.Name())
	t.Cleanup(func() {
		_ = globalconfig.RemoveProjectInfo(projectName)
	})
	app, err := NewApp(t.TempDir(), false)
	require.NoError(t, err)
	app.Name = projectName
	app.Type = nodeps.AppTypePHP
	return app
}

func setGlobalRouterPorts(t *testing.T, http, https, mailpitHTTP, mailpitHTTPS, xhguiHTTP, xhguiHTTPS string) {
	t.Helper()
	g := &globalconfig.DdevGlobalConfig
	fields := []*string{&g.RouterHTTPPort, &g.RouterHTTPSPort, &g.RouterMailpitHTTPPort, &g.RouterMailpitHTTPSPort, &g.RouterXHGuiHTTPPort, &g.RouterXHGuiHTTPSPort}
	values := []string{http, https, mailpitHTTP, mailpitHTTPS, xhguiHTTP, xhguiHTTPS}
	for i, field := range fields {
		orig := *field
		t.Cleanup(func() { *field = orig })
		*field = values[i]
	}
}

func TestWriteConfigOmitsResolvedRouterPorts(t *testing.T) {
	setGlobalRouterPorts(t, "8080", "8443", "18025", "18026", "", "")
	app := newRouterPortsTestApp(t)

	resolvePortsLikeStart(app, map[string]string{"8080": "33000"})
	require.Equal(t, "33000", app.RouterHTTPPort)
	require.Equal(t, "18025", app.MailpitHTTPPort)
	require.Equal(t, nodeps.DdevDefaultXHGuiHTTPPort, app.XHGuiHTTPPort)
	require.NoError(t, app.WriteConfig())

	config := readWrittenConfig(t, app)
	for name := range app.routerPortFields() {
		require.NotContains(t, config, name)
	}
	// Writing the config must not change the resolved ports the running project uses.
	require.Equal(t, "33000", app.RouterHTTPPort)

	// A second start resolves from the configured ports again, so a freed port is used.
	resolvePortsLikeStart(app, nil)
	require.Equal(t, "8080", app.RouterHTTPPort)
}

func TestWriteConfigKeepsProjectRouterPorts(t *testing.T) {
	setGlobalRouterPorts(t, "8080", "8443", "18025", "", "", "")
	app := newRouterPortsTestApp(t)
	app.MailpitHTTPPort = "28025"
	app.XHGuiHTTPSPort = "28142"

	resolvePortsLikeStart(app, map[string]string{"28025": "33001"})
	require.Equal(t, "33001", app.MailpitHTTPPort)
	// A port set after Start() is the project's own setting. It must differ from
	// the resolved port, 8443.
	app.RouterHTTPSPort = "9443"
	require.NotEqual(t, app.resolvedRouterPorts.resolved["router_https_port"], app.RouterHTTPSPort)
	require.NoError(t, app.WriteConfig())

	config := readWrittenConfig(t, app)
	require.Equal(t, "28025", config["mailpit_http_port"])
	require.Equal(t, "28142", config["xhgui_https_port"])
	require.Equal(t, "9443", config["router_https_port"])
	require.NotContains(t, config, "router_http_port")
	require.NotContains(t, config, "xhgui_http_port")
}

func TestWriteConfigOmitsSubstituteGenericWebserverPorts(t *testing.T) {
	app := newRouterPortsTestApp(t)
	app.Type = nodeps.AppTypeGeneric
	app.WebserverType = nodeps.WebserverGeneric
	app.WebExtraExposedPorts = []WebExposedPort{{Name: "node", WebContainerPort: 3000, HTTPPort: 80, HTTPSPort: 443}}

	resolvePortsLikeStart(app, map[string]string{"80": "33000", "443": "33001"})
	require.Equal(t, 33000, app.WebExtraExposedPorts[0].HTTPPort)
	require.NoError(t, app.WriteConfig())

	written, err := NewApp(app.AppRoot, false)
	require.NoError(t, err)
	require.Len(t, written.WebExtraExposedPorts, 1)
	require.Equal(t, 80, written.WebExtraExposedPorts[0].HTTPPort)
	require.Equal(t, 443, written.WebExtraExposedPorts[0].HTTPSPort)
	require.Equal(t, 33000, app.WebExtraExposedPorts[0].HTTPPort)
}

func TestWriteConfigOmitsGlobalRouterPorts(t *testing.T) {
	setGlobalRouterPorts(t, "8080", "8443", "18025", "18026", "18143", "18142")
	app := newRouterPortsTestApp(t)

	resolvePortsLikeStart(app, nil)
	require.Equal(t, "8080", app.RouterHTTPPort)
	require.Equal(t, "18025", app.MailpitHTTPPort)
	require.Equal(t, "18143", app.XHGuiHTTPPort)
	require.NoError(t, app.WriteConfig())

	config := readWrittenConfig(t, app)
	for name := range app.routerPortFields() {
		require.NotContains(t, config, name)
	}
}

// TestWriteConfigKeepsProjectPortsMatchingDefaultOrGlobal checks that a port
// the project set is written even when it equals the DDEV default or the
// global value, so the project keeps it when the global config changes.
func TestWriteConfigKeepsProjectPortsMatchingDefaultOrGlobal(t *testing.T) {
	setGlobalRouterPorts(t, "8080", "8443", "18025", "18026", "", "")
	app := newRouterPortsTestApp(t)
	// The default, where the global config differs.
	app.RouterHTTPPort = nodeps.DdevDefaultRouterHTTPPort
	app.MailpitHTTPPort = nodeps.DdevDefaultMailpitHTTPPort
	// The same value as the global config.
	app.RouterHTTPSPort = "8443"
	app.MailpitHTTPSPort = "18026"

	resolvePortsLikeStart(app, nil)
	require.Equal(t, nodeps.DdevDefaultRouterHTTPPort, app.RouterHTTPPort)
	require.NoError(t, app.WriteConfig())

	config := readWrittenConfig(t, app)
	require.Equal(t, nodeps.DdevDefaultRouterHTTPPort, config["router_http_port"])
	require.Equal(t, "8443", config["router_https_port"])
	require.Equal(t, nodeps.DdevDefaultMailpitHTTPPort, config["mailpit_http_port"])
	require.Equal(t, "18026", config["mailpit_https_port"])
	require.NotContains(t, config, "xhgui_http_port")
	require.NotContains(t, config, "xhgui_https_port")

	written, err := NewApp(app.AppRoot, false)
	require.NoError(t, err)
	require.Equal(t, nodeps.DdevDefaultRouterHTTPPort, written.GetPrimaryRouterHTTPPort())
}

func TestIsRouterPortInUseBindAllInterfaces(t *testing.T) {
	if !nodeps.IsLinux() || nodeps.IsWSL2() {
		// macOS lets a 0.0.0.0 bind share a port with a specific address, and Windows is untested.
		t.Skip("Only Linux refuses a 0.0.0.0 bind while another local address holds the port")
	}
	if !dockerutil.CanCheckHostPortsLocally() {
		t.Skip("Docker host ports can't be checked locally")
	}
	localIPs, err := netutil.GetLocalIPs()
	require.NoError(t, err)
	if len(localIPs) == 0 {
		t.Skip("No non-loopback IPv4 address")
	}
	l, err := net.Listen("tcp", net.JoinHostPort(localIPs[0], "0"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)

	orig := globalconfig.DdevGlobalConfig.RouterBindAllInterfaces
	t.Cleanup(func() { globalconfig.DdevGlobalConfig.RouterBindAllInterfaces = orig })

	globalconfig.DdevGlobalConfig.RouterBindAllInterfaces = false
	require.False(t, isRouterPortInUse(port), "a listener on %s:%s doesn't block the Docker IP", localIPs[0], port)

	globalconfig.DdevGlobalConfig.RouterBindAllInterfaces = true
	require.True(t, isRouterPortInUse(port), "a listener on %s:%s blocks 0.0.0.0", localIPs[0], port)
}
