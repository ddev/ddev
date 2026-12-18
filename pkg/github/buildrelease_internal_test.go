package github

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/go-github/v93/github"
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
	const base = "/ddev/ddev-pr-builds/releases/download/pr-123/"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case base + "checksums.txt", base + "checksums-abc1234.txt":
			_, _ = w.Write([]byte(testChecksums))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	orig := buildReleaseBaseURL
	buildReleaseBaseURL = server.URL
	t.Cleanup(func() { buildReleaseBaseURL = orig })

	asset, err := FindBuildReleaseAsset("ddev", "ddev-pr-builds", "pr-123", "ddev-linux-amd64", "")
	require.NoError(t, err)
	require.Equal(t, server.URL+base+"ddev-linux-amd64-abc1234.zip", asset.URL)
	require.Equal(t, server.URL+base+"checksums-abc1234.txt", asset.ChecksumsURL)
	require.Equal(t, "abc1234", asset.ShortSHA)

	asset, err = FindBuildReleaseAsset("ddev", "ddev-pr-builds", "pr-123", "ddev-linux-amd64", "abc1234def5678abc1234def5678abc1234def56")
	require.NoError(t, err)
	require.Equal(t, server.URL+base+"checksums-abc1234.txt", asset.ChecksumsURL)

	_, err = FindBuildReleaseAsset("ddev", "ddev-pr-builds", "pr-123", "ddev-linux-amd64", "fffffff")
	require.True(t, errors.Is(err, ErrNoBuildRelease))
	require.ErrorContains(t, err, "commit fffffff")

	_, err = FindBuildReleaseAsset("ddev", "ddev-pr-builds", "pr-123", "ddev-macos-arm64", "")
	require.ErrorContains(t, err, "has no ddev-macos-arm64 build")

	_, err = FindBuildReleaseAsset("ddev", "ddev-pr-builds", "pr-999", "ddev-linux-amd64", "")
	require.True(t, errors.Is(err, ErrNoBuildRelease))
}

func TestNewestPullRequestForBranch(t *testing.T) {
	pr := func(number int, ref string, age time.Duration) *github.PullRequest {
		return &github.PullRequest{
			Number:    new(number),
			Head:      &github.PullRequestBranch{Ref: new(ref)},
			UpdatedAt: &github.Timestamp{Time: time.Now().Add(-age)},
		}
	}
	prs := []*github.PullRequest{
		pr(1, "feature", 3*time.Hour),
		pr(2, "other", 0),
		pr(3, "feature", time.Hour),
	}
	require.Equal(t, 3, newestPullRequestForBranch(prs, "feature").GetNumber())
	require.Nil(t, newestPullRequestForBranch(prs, "missing"))
}

func TestFindPRBuildReleaseAsset(t *testing.T) {
	const target = "ddev-linux-amd64"
	const oldSHA = "0767e1b"
	asset := func(name string) *github.ReleaseAsset {
		return &github.ReleaseAsset{Name: new(name), BrowserDownloadURL: new("https://example.com/" + name)}
	}
	oldZip := asset(target + "-" + oldSHA + ".zip")
	oldChecksums := asset("checksums-" + oldSHA + ".txt")
	releases := []*github.RepositoryRelease{
		{TagName: "pr-9349", Assets: []*github.ReleaseAsset{oldZip, asset("checksums.txt")}},
		{TagName: "pr-9352", Assets: []*github.ReleaseAsset{
			asset(target + "-8a8cb07.zip"), asset("checksums-8a8cb07.txt"), asset("checksums.txt"),
			oldZip, oldChecksums,
		}},
	}

	build, pr := findPRBuildReleaseAsset(releases, target, oldSHA)
	require.Equal(t, 9352, pr)
	require.Equal(t, oldZip.GetBrowserDownloadURL(), build.URL)
	require.Equal(t, oldChecksums.GetBrowserDownloadURL(), build.ChecksumsURL)
	require.Equal(t, oldSHA, build.ShortSHA)

	_, pr = findPRBuildReleaseAsset(releases, target, "0000000")
	require.Zero(t, pr)
}
