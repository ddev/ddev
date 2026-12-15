package github

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/go-github/v93/github"
)

// WorkflowRunFilter selects a GitHub Actions workflow run by branch and/or head SHA.
type WorkflowRunFilter struct {
	Branch  string
	HeadSHA string
}

// ErrNoSuccessfulRun is returned by FindWorkflowArtifact when no successful run
// matches the filter.
var ErrNoSuccessfulRun = errors.New("no successful run found")

// GetLatestRelease returns the tag name and HTML page URL of the latest release
// for owner/repo. It uses GitHub's "latest release" endpoint, which excludes
// drafts and prereleases.
func GetLatestRelease(owner, repo string) (tag, htmlURL string, err error) {
	release, err := withAuthFallback(func(ctx context.Context, client *Client) (*github.RepositoryRelease, *github.Response, error) {
		return client.Repositories.GetLatestRelease(ctx, owner, repo)
	})
	if err != nil {
		return "", "", fmt.Errorf("unable to get latest release for %s/%s: %w", owner, repo, err)
	}
	return release.GetTagName(), release.GetHTMLURL(), nil
}

// GetPullRequestHeadSHA returns the head commit SHA of a pull request.
func GetPullRequestHeadSHA(owner, repo string, number int) (string, error) {
	pr, err := withAuthFallback(func(ctx context.Context, client *Client) (*github.PullRequest, *github.Response, error) {
		return client.PullRequests.Get(ctx, owner, repo, number)
	})
	if err != nil {
		return "", fmt.Errorf("unable to look up PR #%d in %s/%s: %w", number, owner, repo, err)
	}
	sha := pr.GetHead().GetSHA()
	if sha == "" {
		return "", fmt.Errorf("could not determine head SHA for PR #%d", number)
	}
	return sha, nil
}

// FindPullRequestsWithCommit returns the numbers of the pull requests whose
// commits include sha, which must be a full SHA. It uses issue search, because
// the commit's pulls endpoint leaves out open PRs from forks. Like the other
// lookups, it works without a token.
func FindPullRequestsWithCommit(owner, repo, sha string) ([]int, error) {
	query := fmt.Sprintf("%s repo:%s/%s is:pr", sha, owner, repo)
	result, err := withAuthFallback(func(ctx context.Context, client *Client) (*github.IssuesSearchResult, *github.Response, error) {
		return client.Search.Issues(ctx, query, &github.SearchOptions{PerPage: 100})
	})
	if err != nil {
		return nil, fmt.Errorf("unable to find pull requests with commit %s in %s/%s: %w", sha, owner, repo, err)
	}
	numbers := make([]int, 0, len(result.Issues))
	for _, issue := range result.Issues {
		numbers = append(numbers, issue.GetNumber())
	}
	return numbers, nil
}

// FindOpenPullRequestForBranch returns the number of the open pull request
// whose head branch is branch. Forks can use the same branch name, so the most
// recently updated one wins.
func FindOpenPullRequestForBranch(owner, repo, branch string) (int, error) {
	var all []*github.PullRequest
	opts := &github.PullRequestListOptions{State: "open", PerPage: 100}
	for page := 1; page <= 5; page++ {
		opts.Page = page
		prs, err := withAuthFallback(func(ctx context.Context, client *Client) ([]*github.PullRequest, *github.Response, error) {
			return client.PullRequests.List(ctx, owner, repo, opts)
		})
		if err != nil {
			return 0, fmt.Errorf("unable to list open pull requests in %s/%s: %w", owner, repo, err)
		}
		all = append(all, prs...)
		if len(prs) < opts.PerPage {
			break
		}
	}
	if pr := newestPullRequestForBranch(all, branch); pr != nil {
		return pr.GetNumber(), nil
	}
	return 0, fmt.Errorf("%s/%s has no open pull request from a branch named %q", owner, repo, branch)
}

// newestPullRequestForBranch returns the most recently updated pull request
// whose head branch is branch, or nil if there is none.
func newestPullRequestForBranch(prs []*github.PullRequest, branch string) *github.PullRequest {
	var best *github.PullRequest
	for _, pr := range prs {
		if pr.GetHead().GetRef() != branch {
			continue
		}
		if best == nil || pr.GetUpdatedAt().After(best.GetUpdatedAt().Time) {
			best = pr
		}
	}
	return best
}

// GetCommitSHA returns the full SHA that ref, such as an abbreviated SHA,
// points to.
func GetCommitSHA(owner, repo, ref string) (string, error) {
	sha, err := withAuthFallback(func(ctx context.Context, client *Client) (string, *github.Response, error) {
		return client.Repositories.GetCommitSHA1(ctx, owner, repo, ref, "")
	})
	if err != nil {
		return "", fmt.Errorf("unable to look up commit %s in %s/%s: %w", ref, owner, repo, err)
	}
	return sha, nil
}

// FindWorkflowArtifact finds the newest successful run of workflowFile matching
// filter and returns the ID of its artifact named artifactName. Listing runs and
// artifacts works anonymously for public repositories, subject to GitHub's
// unauthenticated rate limit.
func FindWorkflowArtifact(owner, repo, workflowFile, artifactName string, filter WorkflowRunFilter) (int64, error) {
	run, err := findSuccessfulRun(filter.Branch, func(branch string) ([]*github.WorkflowRun, error) {
		opts := &github.ListWorkflowRunsOptions{
			Branch:  branch,
			HeadSHA: filter.HeadSHA,
			PerPage: 30,
		}
		runs, err := withAuthFallback(func(ctx context.Context, client *Client) (*github.WorkflowRuns, *github.Response, error) {
			return client.Actions.ListWorkflowRunsByFileName(ctx, owner, repo, workflowFile, opts)
		})
		return runs.GetWorkflowRuns(), err
	})
	if err != nil {
		return 0, err
	}
	if run == nil {
		return 0, fmt.Errorf("%w for %s", ErrNoSuccessfulRun, workflowFile)
	}
	runID := run.GetID()

	artifacts, err := withAuthFallback(func(ctx context.Context, client *Client) (*github.ArtifactList, *github.Response, error) {
		return client.Actions.ListWorkflowRunArtifacts(ctx, owner, repo, runID, &github.ListOptions{PerPage: 100})
	})
	if err != nil {
		return 0, err
	}

	var found *github.Artifact
	for _, a := range artifacts.Artifacts {
		if a.GetName() == artifactName {
			found = a
			break
		}
	}
	if found == nil {
		return 0, fmt.Errorf("workflow run %d has no artifact named %q", runID, artifactName)
	}
	if found.GetExpired() {
		return 0, fmt.Errorf("artifact %q (run %d) has expired; GitHub keeps run artifacts for ~90 days, so choose a newer run", artifactName, runID)
	}
	return found.GetID(), nil
}

// ArtifactDownloadURL returns the short-lived (~1 minute) presigned URL for an
// artifact's .zip. GitHub requires a token for this even on public repositories,
// so unlike the lookups it never retries anonymously.
func ArtifactDownloadURL(owner, repo string, artifactID int64) (string, error) {
	ctx, client, err := GetGitHubClient(true)
	if err != nil {
		return "", err
	}
	u, resp, err := client.Actions.DownloadArtifact(ctx, owner, repo, artifactID, 5)
	if err != nil {
		if tokenErr := HasInvalidGitHubToken(resp); tokenErr != nil {
			return "", tokenErr
		}
		return "", err
	}
	if u == nil {
		return "", fmt.Errorf("GitHub returned no download URL for artifact %d", artifactID)
	}
	return u.String(), nil
}

// findSuccessfulRun returns the newest successful run on branch, or on any
// branch if branch is empty. GitHub's branch filter sometimes returns an
// out-of-date run list, so it checks the latest unfiltered runs first and uses
// the filter only for a branch not among them.
func findSuccessfulRun(branch string, listRuns func(branch string) ([]*github.WorkflowRun, error)) (*github.WorkflowRun, error) {
	if branch != "" {
		runs, err := listRuns("")
		if err != nil {
			return nil, err
		}
		if run := newestSuccessfulRun(runs, branch); run != nil {
			return run, nil
		}
	}
	runs, err := listRuns(branch)
	if err != nil {
		return nil, err
	}
	return newestSuccessfulRun(runs, branch), nil
}

// newestSuccessfulRun returns the most recently created run whose conclusion is
// "success" and, if branch is not empty, whose head branch is branch, or nil if
// there is none.
func newestSuccessfulRun(runs []*github.WorkflowRun, branch string) *github.WorkflowRun {
	var best *github.WorkflowRun
	for _, r := range runs {
		if r.GetConclusion() != "success" || (branch != "" && r.GetHeadBranch() != branch) {
			continue
		}
		if best == nil || r.GetCreatedAt().After(best.GetCreatedAt().Time) {
			best = r
		}
	}
	return best
}
