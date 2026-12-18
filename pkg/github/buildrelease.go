package github

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/go-github/v93/github"
)

// ErrNoBuildRelease is returned by FindBuildReleaseAsset when the builds
// repository has no release for the tag.
var ErrNoBuildRelease = errors.New("no build release found")

// BuildReleaseAsset is a CI build that CI published as a release asset in a
// builds repository, such as ddev/ddev-pr-builds.
type BuildReleaseAsset struct {
	URL          string // the zip, named like ddev-linux-amd64-abc1234.zip
	ChecksumsURL string // sha256sum-format file that lists every asset
	ShortSHA     string // the commit the build is from
}

// buildReleaseBaseURL is a variable so tests can point it at a local server.
var buildReleaseBaseURL = "https://github.com"

// FindBuildReleaseAsset reads a checksums file of the tag's release in
// owner/repo and returns the asset built for artifactName: from checksums.txt
// for the newest build when commit is "", or from checksums-<short SHA>.txt
// for that commit. Release downloads need no token and don't count against
// the GitHub API rate limit. The returned checksum URL is pinned to the build.
func FindBuildReleaseAsset(owner, repo, tag, artifactName, commit string) (BuildReleaseAsset, error) {
	base := fmt.Sprintf("%s/%s/%s/releases/download/%s", buildReleaseBaseURL, owner, repo, tag)
	checksumsURL := base + "/checksums.txt"
	if commit != "" {
		if len(commit) < 7 {
			return BuildReleaseAsset{}, fmt.Errorf("commit SHA %q is too short", commit)
		}
		checksumsURL = fmt.Sprintf("%s/checksums-%s.txt", base, commit[:7])
	}
	req, err := http.NewRequest(http.MethodGet, checksumsURL, nil)
	if err != nil {
		return BuildReleaseAsset{}, err
	}
	req.Header.Set("User-Agent", "ddev")
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return BuildReleaseAsset{}, fmt.Errorf("unable to fetch %s: %w", checksumsURL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		if commit != "" {
			return BuildReleaseAsset{}, fmt.Errorf("%w for commit %s in %s of %s/%s", ErrNoBuildRelease, commit[:7], tag, owner, repo)
		}
		return BuildReleaseAsset{}, fmt.Errorf("%w for %s in %s/%s", ErrNoBuildRelease, tag, owner, repo)
	}
	if resp.StatusCode != http.StatusOK {
		return BuildReleaseAsset{}, fmt.Errorf("unexpected status %q fetching %s", resp.Status, checksumsURL)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return BuildReleaseAsset{}, err
	}
	name, shortSHA := findBuildAsset(string(body), artifactName)
	if name == "" {
		return BuildReleaseAsset{}, fmt.Errorf("release %s in %s/%s has no %s build", tag, owner, repo, artifactName)
	}
	return BuildReleaseAsset{
		URL:          base + "/" + name,
		ChecksumsURL: fmt.Sprintf("%s/checksums-%s.txt", base, shortSHA),
		ShortSHA:     shortSHA,
	}, nil
}

// findBuildAsset returns the asset name for artifactName in a sha256sum-format
// checksums file, and the short commit SHA in that name. The exact match keeps
// ddev-windows-amd64 from matching ddev-windows-amd64-installer.
func findBuildAsset(checksums, artifactName string) (name, shortSHA string) {
	re := regexp.MustCompile(`^` + regexp.QuoteMeta(artifactName) + `-([0-9a-f]{7,40})\.zip$`)
	for line := range strings.SplitSeq(checksums, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		candidate := strings.TrimPrefix(fields[1], "*")
		if m := re.FindStringSubmatch(candidate); m != nil {
			return candidate, m[1]
		}
	}
	return "", ""
}

// FindPRBuildReleaseAsset finds a commit in the published PR builds, including
// commits that a force-push removed from the pull request.
func FindPRBuildReleaseAsset(owner, repo, artifactName, commit string) (BuildReleaseAsset, int, error) {
	if len(commit) < 7 {
		return BuildReleaseAsset{}, 0, fmt.Errorf("commit SHA %q is too short", commit)
	}
	opts := &github.ListOptions{Page: 1, PerPage: 100}
	for opts.Page != 0 {
		releases, err := withAuthFallback(func(ctx context.Context, client *Client) ([]*github.RepositoryRelease, *github.Response, error) {
			page, resp, err := client.Repositories.ListReleases(ctx, owner, repo, opts)
			if err == nil {
				opts.Page = resp.NextPage
			}
			return page, resp, err
		})
		if err != nil {
			return BuildReleaseAsset{}, 0, fmt.Errorf("unable to list build releases for %s/%s: %w", owner, repo, err)
		}
		if asset, pr := findPRBuildReleaseAsset(releases, artifactName, commit[:7]); pr != 0 {
			return asset, pr, nil
		}
	}
	return BuildReleaseAsset{}, 0, fmt.Errorf("%w for commit %s in %s/%s", ErrNoBuildRelease, commit[:7], owner, repo)
}

func findPRBuildReleaseAsset(releases []*github.RepositoryRelease, artifactName, shortSHA string) (BuildReleaseAsset, int) {
	zipName := artifactName + "-" + shortSHA + ".zip"
	checksumsName := "checksums-" + shortSHA + ".txt"
	for _, release := range releases {
		number, ok := strings.CutPrefix(release.GetTagName(), "pr-")
		pr, err := strconv.Atoi(number)
		if !ok || err != nil || pr <= 0 || release.GetDraft() {
			continue
		}
		asset := BuildReleaseAsset{ShortSHA: shortSHA}
		for _, file := range release.Assets {
			switch file.GetName() {
			case zipName:
				asset.URL = file.GetBrowserDownloadURL()
			case checksumsName:
				asset.ChecksumsURL = file.GetBrowserDownloadURL()
			}
		}
		if asset.URL != "" && asset.ChecksumsURL != "" {
			return asset, pr
		}
	}
	return BuildReleaseAsset{}, 0
}
