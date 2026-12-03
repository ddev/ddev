package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

// release is one release cycle from the endoflife.date v1 API.
type release struct {
	Name        string  `json:"name"`
	ReleaseDate string  `json:"releaseDate"`
	IsLts       bool    `json:"isLts"`
	LtsFrom     *string `json:"ltsFrom"`
	Codename    *string `json:"codename"`
	Latest      *struct {
		Name string `json:"name"`
	} `json:"latest"`
}

type client struct {
	http        *http.Client
	githubToken string
}

func newClient() *client {
	token := os.Getenv("GITHUB_TOKEN")
	if token == "" {
		token = os.Getenv("GH_TOKEN")
	}
	return &client{http: &http.Client{Timeout: 30 * time.Second}, githubToken: token}
}

// get returns the status code and body of a GET request; only a network
// error is an error.
func (c *client) get(url string) (int, []byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", "ddev-upstream-check")
	if c.githubToken != "" && strings.HasPrefix(url, "https://api.github.com/") {
		req.Header.Set("Authorization", "Bearer "+c.githubToken)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return resp.StatusCode, body, err
}

func (c *client) getJSON(url string, v any) error {
	status, body, err := c.get(url)
	if err != nil {
		return fmt.Errorf("GET %s: %w", url, err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("GET %s: HTTP %d", url, status)
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("GET %s: %w", url, err)
	}
	return nil
}

func (c *client) eolReleases(product string) ([]release, error) {
	var resp struct {
		Result struct {
			Releases []release `json:"releases"`
		} `json:"result"`
	}
	err := c.getJSON("https://endoflife.date/api/v1/products/"+product+"/", &resp)
	return resp.Result.Releases, err
}

// githubLatest returns the tag of a repository's latest release, without a leading "v".
func (c *client) githubLatest(repo string) (string, error) {
	var resp struct {
		TagName string `json:"tag_name"`
	}
	err := c.getJSON("https://api.github.com/repos/"+repo+"/releases/latest", &resp)
	return strings.TrimPrefix(resp.TagName, "v"), err
}

// dockerHubNote says whether an official Docker Hub image has a tag yet.
func (c *client) dockerHubNote(image, tag string) string {
	status, _, err := c.get("https://hub.docker.com/v2/repositories/library/" + image + "/tags/" + tag)
	switch {
	case err != nil:
		return fmt.Sprintf("Couldn't check Docker Hub for `%s:%s`: %v", image, tag, err)
	case status == http.StatusOK:
		return fmt.Sprintf("Docker Hub has `%s:%s`.", image, tag)
	case status == http.StatusNotFound:
		return fmt.Sprintf("Docker Hub has no `%s:%s` image yet.", image, tag)
	default:
		return fmt.Sprintf("Couldn't check Docker Hub for `%s:%s`: HTTP %d", image, tag, status)
	}
}

const issueLabel = "upstream-release"

// fileIssues opens an issue for each finding whose title no issue has, open or closed.
func fileIssues(repo string, findings []finding) error {
	if len(findings) == 0 {
		return nil
	}
	if out, err := exec.Command("gh", "label", "create", issueLabel, "-R", repo, "--force",
		"--color", "FBCA04", "--description", "Opened by cmd/upstream-check").CombinedOutput(); err != nil {
		return fmt.Errorf("gh label create: %v: %s", err, out)
	}
	out, err := exec.Command("gh", "issue", "list", "-R", repo, "--label", issueLabel,
		"--state", "all", "--limit", "1000", "--json", "title").Output()
	if err != nil {
		return fmt.Errorf("gh issue list: %w", err)
	}
	var existing []struct {
		Title string `json:"title"`
	}
	if err := json.Unmarshal(out, &existing); err != nil {
		return fmt.Errorf("gh issue list: %w", err)
	}
	seen := map[string]bool{}
	for _, e := range existing {
		seen[e.Title] = true
	}
	for _, f := range findings {
		if seen[f.Title] {
			fmt.Printf("Issue exists: %s\n", f.Title)
			continue
		}
		out, err := exec.Command("gh", "issue", "create", "-R", repo, "--title", f.Title,
			"--body", f.Body+issueFooter, "--label", issueLabel).CombinedOutput()
		if err != nil {
			return fmt.Errorf("gh issue create %q: %v: %s", f.Title, err, out)
		}
		fmt.Printf("Opened %s", out)
	}
	return nil
}

const issueFooter = "\n\n---\nOpened by `cmd/upstream-check` (`.github/workflows/upstream-check.yml`). " +
	"It won't open an issue with this title again, even after this one is closed."
