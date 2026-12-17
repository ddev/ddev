package ddevapp_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ddev/ddev/pkg/ddevapp"
	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/testcommon"
	"github.com/ddev/ddev/pkg/versionconstants"
	"github.com/moby/moby/api/types/mount"
	"github.com/stretchr/testify/require"
)

// TestWebCAROOTCopied checks that web gets the host's root CA without
// mounting ddev-global-cache, and signs its certificate with it.
func TestWebCAROOTCopied(t *testing.T) {
	caRoot := globalconfig.GetCAROOT()
	if caRoot == "" {
		t.Skip("mkcert is not set up on the host")
	}
	hostCA, err := os.ReadFile(filepath.Join(caRoot, "rootCA.pem"))
	require.NoError(t, err)

	origDir, _ := os.Getwd()
	testcommon.ClearDockerEnv()
	app, err := ddevapp.NewApp(TestSites[0].Dir, true)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = os.Chdir(origDir)
		require.NoError(t, app.Stop(true, false))
	})
	require.NoError(t, app.Stop(true, false))
	require.NoError(t, app.Start())

	for _, service := range []string{"web", "db"} {
		c, err := dockerutil.InspectContainer(ddevapp.GetContainerName(app, service))
		require.NoError(t, err)
		for _, m := range c.Mounts {
			require.False(t, m.Type == mount.TypeVolume && m.Name == "ddev-global-cache", "%s should not mount ddev-global-cache", service)
		}
	}

	out, _, err := app.Exec(&ddevapp.ExecOpts{Cmd: `cat "$CAROOT/rootCA.pem"`})
	require.NoError(t, err)
	require.Equal(t, strings.TrimSpace(string(hostCA)), strings.TrimSpace(out))

	out, _, err = app.Exec(&ddevapp.ExecOpts{Cmd: `cat /mnt/ddev-global-cache/mkcert/rootCA.pem`})
	require.NoError(t, err)
	require.Equal(t, strings.TrimSpace(string(hostCA)), strings.TrimSpace(out), "the old CAROOT path should still lead to the CA")

	uid, _, _ := dockerutil.GetContainerUser()
	out, _, err = app.Exec(&ddevapp.ExecOpts{Cmd: `stat -c "%u %a" "$CAROOT/rootCA-key.pem"`})
	require.NoError(t, err)
	require.Equal(t, uid+" 600", strings.TrimSpace(out))

	out, _, err = app.Exec(&ddevapp.ExecOpts{Cmd: `openssl verify -CAfile "$CAROOT/rootCA.pem" /etc/ssl/certs/master.crt`})
	require.NoError(t, err, "web should sign its certificate with the host's root CA, output=%s", out)

	// Restarting only web recreates its container without a full start
	require.NoError(t, app.RestartServices([]string{"web"}, ddevapp.StartOptions{}))
	out, _, err = app.Exec(&ddevapp.ExecOpts{Cmd: `openssl verify -CAfile "$CAROOT/rootCA.pem" /etc/ssl/certs/master.crt`})
	require.NoError(t, err, "recreated web should sign its certificate with the host's root CA, output=%s", out)
}

// TestServicesTrustDdevCA checks that extra services trust the project's certificate
// from the start, unless x-ddev.omit-ddev-certificates is set.
func TestServicesTrustDdevCA(t *testing.T) {
	caRoot := globalconfig.GetCAROOT()
	if caRoot == "" {
		t.Skip("mkcert is not set up on the host")
	}
	hostCA, err := os.ReadFile(filepath.Join(caRoot, "rootCA.pem"))
	require.NoError(t, err)

	origDir, _ := os.Getwd()
	testcommon.ClearDockerEnv()
	app, err := ddevapp.NewApp(TestSites[0].Dir, true)
	require.NoError(t, err)
	composeFile := app.GetConfigPath("docker-compose.catrust.yaml")
	t.Cleanup(func() {
		_ = os.Chdir(origDir)
		require.NoError(t, app.Stop(true, false))
		_ = os.Remove(composeFile)
	})
	require.NoError(t, os.WriteFile(composeFile, []byte(`services:
  trusting:
    image: `+versionconstants.UtilitiesImage+`
    command: tail -f /dev/null
    environment:
      SSL_CERT_FILE: /etc/ssl/certs/ca-certificates.crt
  untrusting:
    image: `+versionconstants.UtilitiesImage+`
    command: tail -f /dev/null
    # OrbStack adds the CAs trusted on the host, mkcert's among them.
    labels:
      dev.orbstack.add-ca-certificates: "false"
    x-ddev:
      omit-ddev-certificates: true
`), 0644))
	run := func(service string, cmd string) (string, error) {
		out, stderr, err := app.Exec(&ddevapp.ExecOpts{Service: service, Cmd: cmd})
		return strings.TrimSpace(out + stderr), err
	}

	require.NoError(t, app.Stop(true, false))
	require.NoError(t, app.Start())
	out, err := run("web", "cat /usr/local/share/ca-certificates/mkcert_*.crt")
	require.NoError(t, err, out)
	require.Equal(t, strings.TrimSpace(string(hostCA)), out)

	// Reach web directly by container name, whose certificate is signed by the
	// same CA. The project URL goes through the router, which a container on
	// socktainer 1.6.1 can't reach when the router was already running,
	// https://github.com/socktainer/socktainer/issues/505
	// Curl before the second start, which reruns /start.sh in web and returns
	// before the webserver listens again.
	curl := "curl -sS -o /dev/null https://" + ddevapp.GetContainerName(app, "web")
	out, err = run("trusting", curl)
	require.NoError(t, err, out)
	// curl exits 60 when it can't verify the certificate, unlike a refused connection.
	out, err = run("untrusting", curl)
	require.Error(t, err, out)
	require.Contains(t, out, "curl: (60)")

	// A second start reuses the containers, which must not get a second copy.
	require.NoError(t, app.Start())
	out, err = run("trusting", "grep -c 'BEGIN DDEV mkcert root CA' /etc/ssl/certs/ca-certificates.crt")
	require.NoError(t, err, out)
	require.Equal(t, "1", out)
	// SSL_CERT_FILE names the system bundle, which keeps its rebuild directory
	out, err = run("trusting", "cat /usr/local/share/ca-certificates/ddev-mkcert-rootCA.crt")
	require.NoError(t, err, out)
	require.Equal(t, strings.TrimSpace(string(hostCA)), out)
	out, err = run("trusting", `cat "$NODE_EXTRA_CA_CERTS"`)
	require.NoError(t, err, out)
	require.Equal(t, strings.TrimSpace(string(hostCA)), out)
	out, err = run("trusting", "ls "+ddevapp.CAROOTContainerDir)
	require.NoError(t, err, out)
	require.Equal(t, "rootCA.pem", out, "only web gets the key")

	out, err = run("untrusting", `echo "${NODE_EXTRA_CA_CERTS:-unset}"`)
	require.NoError(t, err, out)
	require.Equal(t, "unset", out)
}
