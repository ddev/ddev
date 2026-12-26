package ddevapp_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/netutil"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/testcommon"
	asrt "github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestExtraPortExpose tests exposing additional ports with web_extra_exposed_ports.
// It also tests web_extra_daemons
func TestExtraPortExpose(t *testing.T) {
	if nodeps.IsEnvFalse("DDEV_RUN_TEST_ANYWAY") && (dockerutil.IsColima() || dockerutil.IsLima() || dockerutil.IsRancherDesktop()) {
		t.Skip("skipping on Lima/Colima because of unpredictable behavior, unable to connect")
	}
	if nodeps.IsAppleSilicon() && dockerutil.IsDockerDesktop() && nodeps.IsEnvFalse("DDEV_RUN_TEST_ANYWAY") {
		t.Skip("Skipping on Docker Desktop/Apple Silicon to ignore problems with 'connection reset by peer'")
	}
	assert := asrt.New(t)

	site := TestSites[0]

	testcommon.ClearDockerEnv()
	app := new(ddevapp.DdevApp)
	err := app.Init(site.Dir)
	assert.NoError(err)

	t.Cleanup(func() {
		err = app.Stop(true, false)
		assert.NoError(err)
		_ = os.RemoveAll(filepath.Join(app.AppRoot, "testfile1.html"))
	})

	err = os.WriteFile(filepath.Join(app.AppRoot, "testfile.html"), []byte(`this is test1 in root`), 0755)
	require.NoError(t, err)
	err = os.MkdirAll(filepath.Join(app.AppRoot, "sub"), 0777)
	require.NoError(t, err)
	err = os.WriteFile(filepath.Join(app.AppRoot, "sub", "testfile.html"), []byte(`this is test2 in root/sub`), 0755)
	require.NoError(t, err)

	err = os.MkdirAll(filepath.Join(app.AppRoot, "sub", "third"), 0777)
	require.NoError(t, err)
	err = os.WriteFile(filepath.Join(app.AppRoot, "sub", "third", "testfile.html"), []byte(`this is test3 in root/sub/third`), 0755)
	require.NoError(t, err)

	app.WebExtraExposedPorts = []ddevapp.WebExposedPort{
		{Name: "first", WebContainerPort: 3000, HTTPPort: 2999, HTTPSPort: 3000},
		{Name: "second", WebContainerPort: 4000, HTTPPort: 3999, HTTPSPort: 4000, AdditionalHostnames: []string{"second.${DDEV_SITENAME}"}},
		{Name: "third", WebContainerPort: 5000, AdditionalHostnames: []string{"third.${DDEV_SITENAME}"}},
	}
	app.WebExtraDaemons = []ddevapp.WebExtraDaemon{
		{Name: "FirstDaemon", Command: "php -S 0.0.0.0:3000", Directory: "/var/www/html"},
		{Name: "SecondDaemon", Command: "php -S 0.0.0.0:4000", Directory: "/var/www/html/sub"},
		{Name: "ThirdDaemon", Command: "php -S 0.0.0.0:5000", Directory: "/var/www/html/sub/third"},
	}
	// The daemons must not depend on whether an AI agent ran `ddev start`.
	t.Setenv("AI_AGENT", "test-agent")
	err = app.Start()
	if err != nil {
		logs, logErr := exec.RunCommand("docker", []string{"logs", "ddev-" + app.Name + "-web"})
		t.Fatalf("app failed to start: %v, logErr=%v logs=%v", err, logErr, logs)
	}

	stdout, _, err := app.Exec(&ddevapp.ExecOpts{Cmd: `echo "$AI_AGENT"`})
	require.NoError(t, err)
	require.Equal(t, "test-agent", strings.TrimSpace(stdout))
	// Print only AI_AGENT, the rest of the environment can hold secrets.
	stdout, _, err = app.Exec(&ddevapp.ExecOpts{Cmd: `set -o pipefail; tr '\0' '\n' </proc/$(pgrep -x supervisord)/environ | { grep '^AI_AGENT=' || true; }`})
	require.NoError(t, err)
	require.Empty(t, stdout, "supervisord should not inherit AI_AGENT")

	// Careful with portsToTest because https ports won't work on GitHub Actions Colima tests (although they work fine on normal Mac)
	portsToTest := []string{"3000", "4000"}
	if app.CanUseHTTPOnly() {
		portsToTest = []string{"2999", "3999"}
	}

	for i, p := range portsToTest {
		baseURL := netutil.BaseURLFromFullURL(app.GetPrimaryURL())
		url := fmt.Sprintf("%s:%s/testfile.html", baseURL, p)
		testcommon.RequireLocalHTTPContent(t, url, fmt.Sprintf("this is test%d", i+1),
			testcommon.WithMessagef("exposed port %s should serve testfile.html", p))
	}

	var urls []string
	for _, u := range app.GetWebExtraExposedURLs() {
		urls = append(urls, u.URL)
	}
	for hostname, expected := range map[string]string{"second": "this is test2", "third": "this is test3"} {
		url := strings.Replace(app.GetPrimaryURL(), "://", "://"+hostname+".", 1)
		require.Contains(t, urls, url)
		testcommon.RequireLocalHTTPContent(t, url+"/testfile.html", expected,
			testcommon.WithMessagef("hostname %s should serve testfile.html", hostname))
	}
}
