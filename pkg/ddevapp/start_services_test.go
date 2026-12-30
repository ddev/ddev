package ddevapp_test

import (
	"os"
	"testing"

	"github.com/ddev/ddev/pkg/config/types"
	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/stretchr/testify/require"
)

// TestStartStopServices checks starting services with their dependencies, and stopping them with their dependents.
// See https://github.com/ddev/ddev/issues/9133
func TestStartStopServices(t *testing.T) {
	site := TestSites[0]

	app, err := ddevapp.NewApp(site.Dir, false)
	require.NoError(t, err)

	composePath := app.GetConfigPath("docker-compose.start-services.yaml")
	t.Cleanup(func() {
		_ = app.Stop(true, false)
		_ = os.RemoveAll(composePath)
	})
	err = os.WriteFile(composePath, []byte(`services:
  needsdb:
    image: busybox:stable
    init: true
    command: tail -f /dev/null
    depends_on:
      - db
    profiles:
      - optional
  alone:
    image: busybox:stable
    init: true
    command: tail -f /dev/null
    profiles:
      - optional
`), 0644)
	require.NoError(t, err)
	err = app.Stop(true, false)
	require.NoError(t, err)

	containerID := func(service string) string {
		c, err := app.FindContainerByType(service)
		require.NoError(t, err)
		if c == nil {
			return ""
		}
		return c.ID
	}
	start := func(services ...string) error {
		return app.StartWith(ddevapp.StartOptions{Services: services})
	}
	stop := func(service string) []string {
		stopped, err := app.StopServices([]string{service})
		require.NoError(t, err)
		return stopped
	}

	// A db hook must not fail a start that leaves db out.
	app.FailOnHookFail = true
	app.Hooks = map[string][]ddevapp.YAMLTask{"post-start": {{"exec": "true", "service": "db"}}}

	require.Error(t, start("nonexistent"))

	require.NoError(t, start("web"))
	webID := containerID("web")
	require.NotEmpty(t, webID)
	require.Empty(t, containerID("db"))
	require.True(t, app.ServiceReady("web"))
	require.False(t, app.ServiceReady("db"))
	require.NoError(t, app.StartAppForService("web"))
	require.Empty(t, containerID("db"))

	require.Empty(t, stop("db"))
	require.Equal(t, webID, containerID("web"))

	require.NoError(t, start("needsdb"))
	dbID := containerID("db")
	needsDBID := containerID("needsdb")
	require.NotEmpty(t, dbID)
	require.NotEmpty(t, needsDBID)
	require.Empty(t, containerID("alone"))
	require.Equal(t, webID, containerID("web"))

	require.NoError(t, start("needsdb", "alone"))
	require.NotEmpty(t, containerID("alone"))
	require.Equal(t, needsDBID, containerID("needsdb"))
	require.Equal(t, dbID, containerID("db"))
	require.Equal(t, webID, containerID("web"))

	app.XHProfMode = types.XHProfModePrepend
	require.ErrorContains(t, start("xhgui"), "--xhprof-mode=xhgui")
	app.XHProfMode = types.XHProfModeXHGui
	require.NoError(t, start("xhgui"))
	require.True(t, ddevapp.XHGuiStatus(app))
	require.Equal(t, webID, containerID("web"))

	require.Equal(t, []string{"db", "needsdb", "xhgui"}, stop("db"))
	require.Empty(t, containerID("xhgui"))
	require.Empty(t, containerID("db"))
	require.Empty(t, containerID("needsdb"))
	require.NotEmpty(t, containerID("alone"))
	require.Equal(t, webID, containerID("web"))

	require.Equal(t, []string{"web"}, stop("web"))
	require.Empty(t, containerID("web"))
	status, _ := app.SiteStatus()
	require.Equal(t, ddevapp.SiteUnhealthy, status)

	require.Equal(t, []string{"alone"}, stop("alone"))
	status, _ = app.SiteStatus()
	require.Equal(t, ddevapp.SiteStopped, status)
}
