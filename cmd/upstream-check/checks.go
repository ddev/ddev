package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/versionconstants"
	"github.com/moby/moby/client/pkg/versions"
)

type finding struct {
	Title string
	Body  string
}

type ltsRule int

const (
	anyRelease ltsRule = iota
	ltsOnly            // cycles upstream marks as LTS, even before LTS starts
	activeLTS          // LTS cycles whose LTS period has started
)

// eolCheck compares endoflife.date release cycles with what DDEV has.
// Baselines that come from DDEV code clear themselves when DDEV adds the
// version; the literal ones are what DDEV handled when the check was written.
type eolCheck struct {
	product  string // endoflife.date product
	name     string
	baseline string
	literal  bool // baseline is written here, not read from DDEV code
	depth    int  // version segments compared: 1 is majors, 2 is minors
	lts      ltsRule
	where    string
	ready    func(c *client, cycle string) string
}

// githubCheck compares a repository's latest release with what DDEV requires.
type githubCheck struct {
	repo     string
	name     string
	baseline string
	depth    int
	where    string
}

func eolChecks() ([]eolCheck, error) {
	goVersion, err := repoMatch("go.mod", `(?m)^go ([0-9]+\.[0-9]+)`)
	if err != nil {
		return nil, err
	}
	debianCodename, err := repoMatch("containers/ddev-webserver/Dockerfile", `(?m)^ARG BASE_IMAGE=debian:([a-z]+)-slim`)
	if err != nil {
		return nil, err
	}
	traefikMajor, err := repoMatch("containers/ddev-traefik-router/Dockerfile", `FROM traefik:v([0-9]+)`)
	if err != nil {
		return nil, err
	}
	dockerHub := func(image string) func(*client, string) string {
		return func(c *client, cycle string) string { return c.dockerHubNote(image, cycle) }
	}
	return []eolCheck{
		{product: "postgresql", name: "PostgreSQL", baseline: maxVersion(nodeps.ValidPostgresVersions), depth: 1,
			where: "`pkg/nodeps/postgres_values.go` and the `ddev-dbserver` image variants", ready: dockerHub("postgres")},
		{product: "mysql", name: "MySQL LTS", baseline: maxVersion(nodeps.ValidMySQLVersions), depth: 2, lts: ltsOnly,
			where: "`pkg/nodeps/mysql_values.go` and the `ddev-dbserver` image variants (base image from `dhi.io/mysql`)"},
		{product: "mariadb", name: "MariaDB LTS", baseline: maxVersion(nodeps.ValidMariaDBVersions), depth: 2, lts: ltsOnly,
			where: "`pkg/nodeps/mariadb_values.go` and the `ddev-dbserver` image variants", ready: dockerHub("mariadb")},
		{product: "php", name: "PHP", baseline: maxVersion(nodeps.ValidPHPVersions), depth: 2,
			where: "`pkg/nodeps/php_values.go` and `PHP_VERSIONS` in `containers/ddev-webserver/Dockerfile`; " +
				"it needs packages from https://packages.sury.org/php/ and extensions such as Xdebug that support it",
		},
		{product: "nodejs", name: "Node.js LTS", baseline: nodeps.NodeJSDefault, depth: 1, lts: activeLTS,
			where: "`NodeJSDefault` in `pkg/nodeps/values.go` and `NODE_VERSION` in `containers/ddev-webserver/Dockerfile`"},
		{product: "debian", name: "Debian", baseline: debianCodename, depth: 1,
			where: "the `debian:" + debianCodename + "-slim` base images in `containers/`"},
		{product: "go", name: "Go", baseline: goVersion, depth: 2, where: "the `go` line in `go.mod`"},
		{product: "drupal", name: "Drupal", baseline: strings.TrimPrefix(nodeps.AppTypeDrupalLatestStable, nodeps.AppTypeDrupal), depth: 1,
			where: "the `drupal` project types and `AppTypeDrupalLatestStable` in `pkg/nodeps/values.go`"},
		{product: "traefik", name: "Traefik", baseline: traefikMajor, depth: 1,
			where: "`containers/ddev-traefik-router/Dockerfile` and the router configuration DDEV generates"},
		{product: "docker-engine", name: "Docker Engine", literal: true, baseline: "29", depth: 1,
			where: "`DockerMinVersion` and `DockerMinAPIVersion` in `pkg/versionconstants/versionconstants.go`"},
		{product: "podman", name: "Podman", literal: true, baseline: "6", depth: 1,
			where: "`PodmanMinVersion` in `pkg/versionconstants/versionconstants.go`"},
		{product: "composer", name: "Composer", literal: true, baseline: "2", depth: 1, where: "`ComposerDefault` in `pkg/nodeps/php_values.go`"},
		{product: "typo3", name: "TYPO3", literal: true, baseline: "14", depth: 1, where: "the `typo3` project type"},
		{product: "wordpress", name: "WordPress", literal: true, baseline: "7", depth: 1, where: "the `wordpress` and `wp-bedrock` project types"},
		{product: "craft-cms", name: "Craft CMS", literal: true, baseline: "5", depth: 1, where: "the `craftcms` project type"},
		{product: "laravel", name: "Laravel", literal: true, baseline: "13", depth: 1, where: "the `laravel` project type"},
		{product: "symfony", name: "Symfony", literal: true, baseline: "8", depth: 1, where: "the `symfony` project type"},
		{product: "shopware", name: "Shopware", literal: true, baseline: "6.7", depth: 2, where: "the `shopware6` project type"},
		{product: "magento", name: "Magento", literal: true, baseline: "2.4", depth: 2, where: "the `magento2` project type"},
	}, nil
}

func githubChecks() ([]githubCheck, error) {
	xhgui, err := repoMatch("containers/ddev-xhgui/Dockerfile", `FROM ghcr.io/perftools/xhgui:([0-9.]+)`)
	if err != nil {
		return nil, err
	}
	mkcert, err := repoMatch("containers/ddev-webserver/Dockerfile", `(?m)^ARG MKCERT_VERSION=v([0-9.]+)$`)
	if err != nil {
		return nil, err
	}
	return []githubCheck{
		{repo: "socktainer/socktainer", name: "socktainer", baseline: versionconstants.SocktainerMinVersion, depth: 3,
			where: "`SocktainerMinVersion` in `pkg/versionconstants/versionconstants.go`"},
		{repo: "libracoder/kiri", name: "Kiri", baseline: versionconstants.KiriMinVersion, depth: 3,
			where: "`KiriMinVersion` in `pkg/versionconstants/versionconstants.go` and the Kiri version in the docs"},
		{repo: "mutagen-io/mutagen", name: "Mutagen", baseline: versionconstants.RequiredMutagenVersion, depth: 3,
			where: "`RequiredMutagenVersion` in `pkg/versionconstants/versionconstants.go`"},
		{repo: "perftools/xhgui", name: "XHGui", baseline: xhgui, depth: 2,
			where: "`containers/ddev-xhgui/Dockerfile`"},
		{repo: "ddev/mkcert", name: "mkcert", baseline: mkcert, depth: 3,
			where: "`MKCERT_VERSION` in `containers/ddev-webserver/Dockerfile`, which the `Makefile` reads, " +
				"and the test machine setup in `.github/workflows/wsl2-setup.sh` and `.ci-scripts/linux_arm64_setup.sh`"},
	}, nil
}

// runChecks returns a finding for each upstream version newer than DDEV's,
// and one error per check that couldn't run.
func runChecks(c *client, today string) ([]finding, []error) {
	var findings []finding
	var errs []error

	checks, err := eolChecks()
	if err != nil {
		return nil, []error{err}
	}
	for _, ck := range checks {
		releases, err := c.eolReleases(ck.product)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		baseline := ck.baseline
		if ck.product == "debian" {
			if baseline, err = debianVersion(releases, ck.baseline); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		for _, r := range newerCycles(releases, baseline, ck.depth, ck.lts, today) {
			cycle := truncate(r.Name, ck.depth)
			latest := r.Name
			if r.Latest != nil {
				latest = r.Latest.Name
			}
			body := fmt.Sprintf("%s %s is out upstream (cycle %s, latest %s, released %s). DDEV is at %s.\n\nWhere DDEV tracks it: %s.",
				ck.name, cycle, r.Name, latest, r.ReleaseDate, baseline, ck.where)
			if ck.literal {
				body += "\n\nWhen DDEV supports it, raise this check's baseline in `cmd/upstream-check/checks.go`."
			}
			if ck.ready != nil {
				body += "\n\n" + ck.ready(c, cycle)
			}
			body += "\n\nSource: https://endoflife.date/" + ck.product
			findings = append(findings, finding{Title: "Upstream release: " + ck.name + " " + cycle, Body: body})
		}
	}

	ghChecks, err := githubChecks()
	if err != nil {
		return findings, append(errs, err)
	}
	for _, ck := range ghChecks {
		latest, err := c.githubLatest(ck.repo)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !versions.GreaterThan(truncate(latest, ck.depth), truncate(ck.baseline, ck.depth)) {
			continue
		}
		version := truncate(latest, ck.depth)
		body := fmt.Sprintf("%s %s is out upstream; DDEV is at %s.\n\nWhere DDEV tracks it: %s.\n\nRelease: https://github.com/%s/releases/tag/v%s",
			ck.name, latest, ck.baseline, ck.where, ck.repo, latest)
		if ck.repo == "perftools/xhgui" {
			body = strings.Replace(body, "/tag/v", "/tag/", 1)
		}
		findings = append(findings, finding{Title: "Upstream release: " + ck.name + " " + version, Body: body})
	}
	return findings, errs
}

// newerCycles returns the cycles released by today that are newer than
// baseline in their first depth segments, newest first, with one cycle per
// truncated version (WordPress 8.0 and 8.1 at depth 1 give only 8.1).
func newerCycles(releases []release, baseline string, depth int, lts ltsRule, today string) []release {
	var out []release
	seen := map[string]bool{}
	base := truncate(baseline, depth)
	for _, r := range releases {
		if r.ReleaseDate == "" || r.ReleaseDate > today {
			continue
		}
		if lts == ltsOnly && !r.IsLts {
			continue
		}
		if lts == activeLTS && (!r.IsLts || r.LtsFrom == nil || *r.LtsFrom > today) {
			continue
		}
		v := truncate(r.Name, depth)
		if seen[v] || !versions.GreaterThan(v, base) {
			continue
		}
		seen[v] = true
		out = append(out, r)
	}
	return out
}

// debianVersion returns the version endoflife.date gives a Debian codename.
func debianVersion(releases []release, codename string) (string, error) {
	for _, r := range releases {
		if r.Codename != nil && strings.EqualFold(*r.Codename, codename) {
			return r.Name, nil
		}
	}
	return "", fmt.Errorf("endoflife.date has no Debian release named %q", codename)
}

// truncate keeps the first depth dot-separated segments of a version.
func truncate(v string, depth int) string {
	parts := strings.Split(v, ".")
	if len(parts) > depth {
		parts = parts[:depth]
	}
	return strings.Join(parts, ".")
}

func maxVersion(m map[string]bool) string {
	best := ""
	for v := range m {
		if best == "" || versions.GreaterThan(v, best) {
			best = v
		}
	}
	return best
}

// repoMatch returns the first submatch of pattern in a file relative to the repository root.
func repoMatch(file, pattern string) (string, error) {
	content, err := os.ReadFile(filepath.FromSlash(file))
	if err != nil {
		return "", fmt.Errorf("%w (run from the repository root)", err)
	}
	m := regexp.MustCompile(pattern).FindSubmatch(content)
	if m == nil {
		return "", fmt.Errorf("%s: no match for %s", file, pattern)
	}
	return string(m[1]), nil
}
