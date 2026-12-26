package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/go-github/v93/github"
)

// Aliases to avoid direct imports

type Client = github.Client
type ListOptions = github.ListOptions
type Repository = github.Repository
type SearchOptions = github.SearchOptions

var (
	// githubContext is the Go context used for GitHub API requests
	githubContext context.Context
	// githubClient is the singleton instance of Client
	githubClient *Client
	// githubClientErr holds any error from initializing githubClient
	githubClientErr error
	// githubClientNoAuth is the singleton instance of Client without authentication
	githubClientNoAuth *Client
	// githubClientNoAuthErr holds any error from initializing githubClientNoAuth
	githubClientNoAuthErr error
	// githubClientOnce ensures githubClient is initialized only once
	githubClientOnce sync.Once
)

// GetGitHubClient returns a context and a singleton GitHub client, initializing it once.
// With withAuth, it returns the token-authenticated client; otherwise the no-auth client.
// The returned error is non-nil if the requested client failed to initialize.
func GetGitHubClient(withAuth bool) (context.Context, *Client, error) {
	githubClientOnce.Do(func() {
		githubContext = context.Background()
		// Build the no-auth client, respecting any proxy set in the environment
		githubClientNoAuth, githubClientNoAuthErr = github.NewClient(github.WithEnvProxy())
		// Clone with an auth token if one is set, otherwise reuse the no-auth client
		if githubToken, _ := GetGitHubToken(); githubClientNoAuthErr == nil && githubToken != "" {
			githubClient, githubClientErr = githubClientNoAuth.Clone(github.WithAuthToken(githubToken))
		} else {
			githubClient, githubClientErr = githubClientNoAuth, githubClientNoAuthErr
		}
	})
	if withAuth {
		return githubContext, githubClient, githubClientErr
	}
	return githubContext, githubClientNoAuth, githubClientNoAuthErr
}

// withAuthFallback runs fn with the authenticated GitHub client and, if GitHub
// rejects the configured token with 401, retries once with the no-auth client.
// Errors are annotated with GitHub rate-limit details, plus the invalid-token
// hint after a 401 or 404 with a token set.
func withAuthFallback[T any](fn func(ctx context.Context, client *Client) (T, *github.Response, error)) (T, error) {
	var zero T
	ctx, client, clientErr := GetGitHubClient(true)
	if clientErr != nil {
		return zero, clientErr
	}
	result, resp, err := fn(ctx, client)
	var tokenErr error
	if err != nil {
		// The API rejects a bad token with 401. A 404 means the resource is
		// missing or private, which an anonymous retry cannot change.
		if tokenErr = HasInvalidGitHubToken(resp); tokenErr != nil && resp.StatusCode == http.StatusUnauthorized {
			if ctx, client, clientErr = GetGitHubClient(false); clientErr != nil {
				return zero, clientErr
			}
			result, resp, err = fn(ctx, client)
		}
	}
	if err != nil {
		detail := rateLimitDetail(resp)
		if tokenErr != nil {
			detail += "\nError: " + tokenErr.Error()
		}
		return zero, fmt.Errorf("%w%s", err, detail)
	}
	return result, nil
}

// rateLimitDetail returns a human-readable GitHub rate-limit suffix for error
// messages, or an empty string when no rate information is available. When no
// token is set it appends a hint, since authenticated requests get a much
// higher rate limit than anonymous ones.
func rateLimitDetail(resp *github.Response) string {
	if resp == nil || resp.Rate.Limit == 0 {
		return ""
	}
	resetIn := time.Until(resp.Rate.Reset.Time).Round(time.Second)
	detail := fmt.Sprintf("\nGitHub API Rate Limit: %d/%d remaining (resets in %s)", resp.Rate.Remaining, resp.Rate.Limit, resetIn)
	if !HasGitHubToken() {
		detail += "\nSet DDEV_GITHUB_TOKEN, GH_TOKEN, or GITHUB_TOKEN to raise the rate limit."
	}
	return detail
}

// isNotFound reports whether err is a GitHub 404 response.
func isNotFound(err error) bool {
	var errResp *github.ErrorResponse
	return errors.As(err, &errResp) && errResp.Response != nil && errResp.Response.StatusCode == http.StatusNotFound
}

// newestRelease returns the non-draft release with the latest created_at,
// or nil if there is none.
func newestRelease(releases []*github.RepositoryRelease) *github.RepositoryRelease {
	var newest *github.RepositoryRelease
	for _, r := range releases {
		if !r.GetDraft() && (newest == nil || r.GetCreatedAt().After(newest.GetCreatedAt().Time)) {
			newest = r
		}
	}
	return newest
}

// GetGitHubRelease gets the tarball URL and version for a GitHub repository release.
// With an empty requestedVersion it returns the release GitHub marks as latest,
// or the newest non-draft release when every release is a prerelease.
func GetGitHubRelease(owner, repo, requestedVersion string) (tarballURL, downloadedRelease string, err error) {
	var release *github.RepositoryRelease
	if requestedVersion != "" {
		release, err = withAuthFallback(func(ctx context.Context, client *Client) (*github.RepositoryRelease, *github.Response, error) {
			return client.Repositories.GetReleaseByTag(ctx, owner, repo, requestedVersion)
		})
		if isNotFound(err) {
			return "", "", fmt.Errorf("no release found for %v with tag %v", repo, requestedVersion)
		}
	} else {
		release, err = withAuthFallback(func(ctx context.Context, client *Client) (*github.RepositoryRelease, *github.Response, error) {
			return client.Repositories.GetLatestRelease(ctx, owner, repo)
		})
		// A 404 means there is no latest release, e.g. only prereleases. GitHub's
		// list order is unreliable, so pick the newest by created_at, as it does.
		if isNotFound(err) {
			var releases []*github.RepositoryRelease
			releases, err = withAuthFallback(func(ctx context.Context, client *Client) ([]*github.RepositoryRelease, *github.Response, error) {
				return client.Repositories.ListReleases(ctx, owner, repo, &ListOptions{PerPage: 100})
			})
			release = newestRelease(releases)
			if err == nil && release == nil {
				return "", "", fmt.Errorf("no releases found for %v", repo)
			}
		}
	}
	if err != nil {
		return "", "", fmt.Errorf("unable to get releases for %v: %w", repo, err)
	}

	return release.GetTarballURL(), release.GetTagName(), nil
}

// TooManyRequestsDetail returns a suffix for the error message of a 429 response:
// its Retry-After header, and for GitHub, whether the request used a token.
func TooManyRequestsDetail(resp *http.Response) string {
	var detail string
	if retryAfter := resp.Header.Get("Retry-After"); retryAfter != "" {
		detail = fmt.Sprintf(" (Retry-After: %s)", retryAfter)
	}
	if resp.Request == nil || !isGitHubURL(resp.Request.URL.String()) {
		return detail
	}
	_, tokenVariable := GetGitHubToken()
	switch {
	case tokenVariable == "":
		detail += ", set DDEV_GITHUB_TOKEN, GH_TOKEN, or GITHUB_TOKEN to raise the rate limit"
	case resp.Request.Header.Get("Authorization") == "":
		detail += ", without a token because GitHub rejected " + tokenVariable
	default:
		detail += ", using " + tokenVariable
	}
	return detail
}

// GetGitHubHeaders returns headers to be used in GitHub requests if the URL is for GitHub.
// See https://docs.github.com/en/rest/authentication/authenticating-to-the-rest-api
func GetGitHubHeaders(requestURL string) map[string]string {
	headers := map[string]string{}
	if !isGitHubURL(requestURL) {
		return headers
	}
	if githubToken, _ := GetGitHubToken(); githubToken != "" {
		headers["Authorization"] = "Bearer " + githubToken
		// Use the same header as in vendor/github.com/google/go-github/v93/github/github.go
		headers["X-Github-Api-Version"] = "2022-11-28"
	}
	return headers
}

// isGitHubURL checks if the given URL is for GitHub, any subdomain of GitHub, or
// raw.githubusercontent.com. Other githubusercontent.com hosts are left out,
// because they serve signed URLs that need no token.
func isGitHubURL(requestURL string) bool {
	if requestURL == "" {
		return false
	}
	u, err := url.Parse(requestURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Host)
	return host == "github.com" || strings.HasSuffix(host, ".github.com") || host == "raw.githubusercontent.com"
}

// GetGitHubToken returns the GitHub token from the environment and the name of the variable it was found in.
func GetGitHubToken() (string, string) {
	for _, token := range []string{"DDEV_GITHUB_TOKEN", "GH_TOKEN", "GITHUB_TOKEN"} {
		if githubToken := os.Getenv(token); githubToken != "" {
			return githubToken, token
		}
	}
	return "", ""
}

// HasGitHubToken returns true if a GitHub token is set in the environment.
func HasGitHubToken() bool {
	token, _ := GetGitHubToken()
	return token != ""
}

// HasInvalidGitHubToken checks if the response indicates an invalid GitHub token.
// This is possible if we get 401 or 404 response.
func HasInvalidGitHubToken(response any) error {
	var httpResp *http.Response
	switch r := response.(type) {
	case *github.Response:
		if r == nil {
			return nil
		}
		httpResp = r.Response
	case *http.Response:
		httpResp = r
	default:
		return nil
	}
	if httpResp == nil || httpResp.Request == nil {
		return nil
	}
	if !isGitHubURL(httpResp.Request.URL.String()) {
		return nil
	}
	_, tokenVariable := GetGitHubToken()
	if tokenVariable == "" {
		return nil
	}
	if httpResp.StatusCode == http.StatusUnauthorized {
		return fmt.Errorf("using %s, which is invalid or lacks required permissions", tokenVariable)
	}
	if httpResp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("using %s, which may be invalid or lack permissions", tokenVariable)
	}
	return nil
}
