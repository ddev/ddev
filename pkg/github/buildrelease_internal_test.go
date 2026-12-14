package github

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

const testChecksums = `1111111111111111111111111111111111111111111111111111111111111111  ddev-linux-amd64-abc1234.zip
2222222222222222222222222222222222222222222222222222222222222222  ddev-windows-amd64-installer-abc1234.zip
3333333333333333333333333333333333333333333333333333333333333333  ddev-windows-amd64-abc1234.zip
`

func TestFindBuildAsset(t *testing.T) {
	name, sha := findBuildAsset(testChecksums, "ddev-linux-amd64")
	require.Equal(t, "ddev-linux-amd64-abc1234.zip", name)
	require.Equal(t, "abc1234", sha)

	name, _ = findBuildAsset(testChecksums, "ddev-windows-amd64")
	require.Equal(t, "ddev-windows-amd64-abc1234.zip", name)

	name, _ = findBuildAsset(testChecksums, "ddev-windows-amd64-installer")
	require.Equal(t, "ddev-windows-amd64-installer-abc1234.zip", name)

	name, sha = findBuildAsset(testChecksums, "ddev-macos-arm64")
	require.Empty(t, name)
	require.Empty(t, sha)

	name, _ = findBuildAsset("4444  *ddev-linux-arm64-0123456.zip\r\n", "ddev-linux-arm64")
	require.Equal(t, "ddev-linux-arm64-0123456.zip", name)
}

func TestFindBuildReleaseAsset(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ddev/ddev-pr-builds/releases/download/pr-123/checksums.txt" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(testChecksums))
	}))
	t.Cleanup(server.Close)
	orig := buildReleaseBaseURL
	buildReleaseBaseURL = server.URL
	t.Cleanup(func() { buildReleaseBaseURL = orig })

	asset, err := FindBuildReleaseAsset("ddev", "ddev-pr-builds", "pr-123", "ddev-linux-amd64")
	require.NoError(t, err)
	require.Equal(t, server.URL+"/ddev/ddev-pr-builds/releases/download/pr-123/ddev-linux-amd64-abc1234.zip", asset.URL)
	require.Equal(t, server.URL+"/ddev/ddev-pr-builds/releases/download/pr-123/checksums.txt", asset.ChecksumsURL)
	require.Equal(t, server.URL+"/ddev/ddev-pr-builds/releases/tag/pr-123", asset.ReleaseURL)
	require.Equal(t, "abc1234", asset.ShortSHA)

	_, err = FindBuildReleaseAsset("ddev", "ddev-pr-builds", "pr-123", "ddev-macos-arm64")
	require.ErrorContains(t, err, "has no ddev-macos-arm64 build")

	_, err = FindBuildReleaseAsset("ddev", "ddev-pr-builds", "pr-999", "ddev-linux-amd64")
	require.True(t, errors.Is(err, ErrNoBuildRelease))
}
