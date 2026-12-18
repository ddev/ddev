#!/usr/bin/env python3

import gzip
import hashlib
import json
import os
import re
import subprocess
import sys
import time
import xml.etree.ElementTree as ET
from pathlib import Path
from urllib.parse import urlencode, urljoin
from urllib.request import Request, urlopen


def fetch(url):
    with urlopen(Request(url, headers={"User-Agent": "DDEV release verification"}), timeout=20) as response:
        return response.read()


def github(path, media_type="application/vnd.github+json"):
    return subprocess.check_output(["gh", "api", "-H", f"Accept: {media_type}", path], timeout=30)


def require(condition, message):
    if not condition:
        raise ValueError(message)


def verify_release(release, repository, tag, commit):
    require(not release["draft"] and release["immutable"], "GitHub release must be published and immutable")
    require(json.loads(github(f"repos/{repository}/commits/{tag}"))["sha"] == commit,
            f"GitHub tag must resolve to candidate commit {commit}")
    assets = {asset["name"]: asset for asset in release["assets"]}
    require(all(asset["state"] == "uploaded" for asset in assets.values()), "GitHub has unfinished asset uploads")
    manifest = assets["checksums.txt"]
    raw = fetch(manifest["browser_download_url"])
    digest = hashlib.sha256(raw).hexdigest()
    require(manifest["digest"] == f"sha256:{digest}", "checksums.txt differs from its GitHub asset digest")
    require(digest == os.environ["CANDIDATE_CHECKSUM"], "published checksums.txt differs from the approved candidate")
    checksums = {}
    for line in raw.decode().splitlines():
        digest, name = line.split(maxsplit=1)
        require(name not in checksums, f"checksums.txt lists {name} twice")
        checksums[name] = f"sha256:{digest}"
    require(checksums and checksums == {name: asset["digest"] for name, asset in assets.items()
                                       if name != "checksums.txt"},
            "published assets differ from checksums.txt")
    return assets


def verify_images():
    result = subprocess.run([".ci-scripts/release-candidate.sh", "check-images"],
                            capture_output=True, text=True, timeout=150)
    require(result.returncode == 0, result.stderr.strip())


def verify_homebrew(repository, tag, assets, prerelease):
    owner = repository.split("/")[0]
    archives = [assets[f"ddev_{platform}-{arch}.{tag}.tar.gz"]
                for platform in ("linux", "macos") for arch in ("amd64", "arm64")]
    formulas = ["homebrew-ddev-edge/contents/Formula/ddev-edge.rb"]
    if not prerelease:
        formulas.append("homebrew-ddev/contents/Formula/ddev.rb")
    for formula in formulas:
        text = github(f"repos/{owner}/{formula}", "application/vnd.github.raw+json").decode()
        for asset in archives:
            digest = asset["digest"].removeprefix("sha256:")
            pattern = rf'url\s+"{re.escape(asset["browser_download_url"])}"\s+sha256\s+"{digest}"'
            require(re.search(pattern, text), f"{formula} does not reference {asset['name']} with its checksum")
    if not prerelease:
        text = github(f"repos/{owner}/homebrew-ddev/contents/Casks/ddev-gui.rb",
                      "application/vnd.github.raw+json").decode()
        version = tag.removeprefix("v")
        asset = assets[f"ddev-gui_macos-universal.{tag}.zip"]
        digest = asset["digest"].removeprefix("sha256:")
        url = asset["browser_download_url"]
        require(f'version "{version}"' in text and f'sha256 "{digest}"' in text
                and f'url "{url}"' in text.replace("#{version}", version),
                f"ddev-gui cask does not reference {asset['name']} with its checksum")


def verify_cloudsmith(version, expected_names):
    base = f"https://api.cloudsmith.io/v1/packages/{os.environ['CLOUDSMITH_ORG']}/{os.environ['CLOUDSMITH_REPO']}/"
    found = set()
    for package_version in (version, f"{version}-1"):
        query = urlencode({"query": f"version:{package_version}", "page_size": 100})
        found.update(package["filename"] for package in json.loads(fetch(f"{base}?{query}"))
                     if package["status_str"] == "Completed")
    missing = expected_names - found
    require(not missing, f"Cloudsmith packages missing or still processing: {', '.join(sorted(missing))}")


def verify_gemfury(expected_packages):
    account = os.environ["FURY_ACCOUNT"]
    apt = gzip.decompress(fetch(f"https://apt.fury.io/{account}/Packages.gz")).decode()
    found = {}
    for stanza in apt.split("\n\n"):
        fields = dict(line.split(": ", 1) for line in stanza.splitlines() if ": " in line)
        if "Filename" in fields and "SHA256" in fields:
            found[Path(fields["Filename"]).name] = fields["SHA256"]
    base = f"https://yum.fury.io/{account}/"
    metadata = ET.fromstring(fetch(urljoin(base, "repodata/repomd.xml")))
    primary = metadata.find("{*}data[@type='primary']/{*}location").get("href")
    rpm = ET.fromstring(gzip.decompress(fetch(urljoin(base, primary))))
    for package in rpm.findall("{*}package"):
        name = Path(package.find("{*}location").get("href")).name
        checksum = package.find("{*}checksum")
        if checksum.get("type") == "sha256":
            found[name] = checksum.text
    missing = {name for name, digest in expected_packages.items() if found.get(name) != digest}
    require(not missing, f"Gemfury packages missing or checksum differs: {', '.join(sorted(missing))}")


def audit(repository, tag, commit, report, mark_published):
    def check(name, operation, delays=(0,)):
        for delay in delays:
            if delay:
                print(f"Retrying {name} in {delay}s: {error}", flush=True)
                time.sleep(delay)
            try:
                result = operation()
                report.append((name, "Verified", ""))
                return result
            except (ValueError, OSError, KeyError, AttributeError, subprocess.SubprocessError, ET.ParseError) as exc:
                error = " ".join(str(exc).splitlines())
        report.append((name, "Failed", error))
        print(f"::error title={name}::{error.replace('%', '%25')}", flush=True)
        return None

    def github_release():
        release = json.loads(github(f"repos/{repository}/releases/tags/{tag}"))
        if not release["draft"]:
            mark_published()
        return verify_release(release, repository, tag, commit)

    assets = check("GitHub release and checksums", github_release)
    if assets is None:
        return

    version = tag.removeprefix("v")
    prerelease = "-" in version
    retry = (0, 15, 30, 60)
    check("Docker Hub images", verify_images)
    check("Homebrew", lambda: verify_homebrew(repository, tag, assets, prerelease), retry)
    if not prerelease:
        def expected_packages():
            names = {f"{package}_{version}_linux_{arch}.{extension}"
                     for package in ("ddev", "ddev-gui", "ddev-wsl2")
                     for arch in ("amd64", "arm64") for extension in ("deb", "rpm")}
            return {name: assets[name]["digest"].removeprefix("sha256:") for name in sorted(names)}

        check("Cloudsmith", lambda: verify_cloudsmith(version, set(expected_packages())), retry)
        check("Gemfury", lambda: verify_gemfury(expected_packages()), retry)

    for name, variable in (("Publish release job (including AUR and Chocolatey where applicable)", "PUBLISH_RESULT"),
                           ("Build provenance", "PROVENANCE_RESULT"),
                           ("Devcontainer publication", "DEVCONTAINER_RESULT")):
        status = os.environ[variable]
        report.append((name, "Succeeded" if status == "success" else "Failed", status))


def main():
    repository = os.environ["GITHUB_REPOSITORY"]
    tag = os.environ["RELEASE_TAG"]
    report = []
    published = False

    def mark_published():
        nonlocal published
        published = True
        with Path(os.environ["GITHUB_OUTPUT"]).open("a") as output:
            print("published=true", file=output)

    audit(repository, tag, os.environ["GITHUB_SHA"], report, mark_published)
    failed = any(status == "Failed" for _, status, _ in report)
    lines = [f"## {'Release verification failed' if failed else 'Release verified'} for {tag}", "",
             "| Check | Status | Details |", "| --- | --- | --- |"]
    for name, status, detail in report:
        lines.append(f"| {name} | {status} | {detail.replace('|', '&#124;')} |")
    repo_url = f"{os.environ['GITHUB_SERVER_URL']}/{repository}"
    lines.extend(["", f"[Workflow run]({repo_url}/actions/runs/{os.environ['GITHUB_RUN_ID']})"])
    if published:
        lines.append(f"[GitHub release]({repo_url}/releases/tag/{tag})")
    if failed:
        lines.append("[Release recovery runbook](https://docs.ddev.com/en/latest/developers/release-management/#if-something-fails)")
        print(f"::error::Release verification failed for {tag}. See the workflow summary for details.")
    summary = "\n".join(lines) + "\n"
    with Path(os.environ["GITHUB_STEP_SUMMARY"]).open("a") as output:
        output.write(summary)
    (Path(os.environ["RUNNER_TEMP"]) / "release-verification.md").write_text(summary)
    return int(failed)


if __name__ == "__main__":
    sys.exit(main())
