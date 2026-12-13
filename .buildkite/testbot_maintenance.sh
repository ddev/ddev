#!/usr/bin/env bash

set -eu -o pipefail

# shellcheck source=lib-disk.sh
source "$(dirname "$0")/lib-disk.sh"

os=$(go env GOOS)

# Keep in sync with wsl2-setup.sh's pin for the GitHub Actions WSL2 runner.
GOTESTSUM_VERSION="1.13.0"

rm -rf ~/.ddev/Test* ~/.ddev/global_config.yaml ~/.ddev/project_list.yaml ~/.ddev/homeadditions ~/.ddev/commands ~/.ddev/bin/docker-buildx* ~/.ddev/bin/docker-compose* ~/.ddev/traefik ~/tmp/ddevtest

# Leftovers of an earlier run: gob has no tolerance for a struct field's Go type
# changing between ddev versions, so a stale cache can fail to decode after an
# upgrade, and a global env file reaches every container of every project after it.
rm -f ~/.ddev/.remote-config ~/.ddev/.sponsorship-data ~/.ddev/.addon-data ~/.ddev/.env ~/.ddev/.env.*

# Latest git won't let you do much in a non-safe directory
git config --global --get-all safe.directory | grep -qx '\*' || git config --global --add safe.directory '*' || true

# Install ngrok if it's not there.
if ! command -v ngrok >/dev/null; then
    case $os in
    darwin)
        brew install homebrew/cask/ngrok
        ;;
    esac
fi

# Install cloudflared if it's not there.
if ! command -v cloudflared >/dev/null; then
    case $os in
    darwin)
        brew install cloudflared
        ;;
    esac
fi

# Install gotestsum if it's not there. WSL2 bots report GOOS=linux and
# already have Homebrew (see test.sh's linuxbrew PATH export), so they take
# the same path as darwin here; native Windows has no package for it, and
# installs into %USERPROFILE%\go\bin, which the Go installer puts on PATH.
if ! command -v gotestsum >/dev/null; then
    case $os in
    darwin | linux)
        brew install gotestsum
        ;;
    windows)
        go install "gotest.tools/gotestsum@v${GOTESTSUM_VERSION}"
        ;;
    esac
fi

# Upgrade various items on various operating systems
case $os in
darwin)
    brew pin buildkite-agent@4
    brew upgrade -y
    # An upgraded cask app is quarantined again, so its next launch waits on a
    # Gatekeeper "Open" dialog that nobody on a testbot can click.
    for app in "/Applications/OrbStack.app" "/Applications/Rancher Desktop.app" "/Applications/Docker.app"; do
        if [ -d "$app" ]; then xattr -dr com.apple.quarantine "$app" || true; fi
    done
    brew uninstall -f mysql-client || true
    for item in coreutils curl golang golangci-lint libpq mkcert mysql-client@8.0; do
        brew install $item || true
    done
    brew link --force libpq
    brew link mysql-client@8.0
    ;;
esac

# Only main builds install the Icinga push checks, so a PR or stale branch
# can't leave its copy behind.
if [ -f ~/.config/ddev-icinga/env ] && [ "${BUILDKITE_BRANCH:-}" = "main" ] && [ "${BUILDKITE_PULL_REQUEST:-false}" = "false" ]; then
    case $os in
    darwin)
        "$(dirname "$0")/icinga/install_icinga_push.sh" || true
        ;;
    windows)
        powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass \
            -File "$(cygpath -w "$(dirname "$0")/icinga/install_icinga_push.ps1")" || true
        ;;
    esac
fi

echo "Deleting unused images with ddev delete images"
ddev delete images -y || true

# Remove any -built images, as we want to make sure tests do the building.
docker rmi -f $(docker images --filter "dangling=true" -q --no-trunc) >/dev/null 2>&1 || true
docker rmi -f $(docker images | awk '/ddev.*-built/ {print $3}' ) >/dev/null 2>&1 || true

# Clean the docker build cache
docker buildx prune -f -a >/dev/null 2>&1 || true
# Remove any images with name '-built'
docker rm -f $(docker ps -aq) >/dev/null 2>&1 || true
docker rmi -f $(docker images | awk '/[-]built/ { print $3 }')  >/dev/null 2>&1 || true

echo "--- cleaning up docker and Test directories"
echo "Warning: deleting all docker containers and deleting ~/.ddev/Test*"
ddev poweroff || true
if [ "$(docker ps -aq | wc -l )" -gt 0 ] ; then
	docker rm -f $(docker ps -aq) >/dev/null 2>&1 || true
fi

docker system prune --volumes --force || true
docker volume prune -a -f || true

# Pruning every unused image on every job would re-pull old database images
# each time; the scheduled testbot_disk_cleanup.sh does that nightly, and this
# does it only when space is already short.
used=$(used_pct || true)
if [ "${used:-0}" -ge "${LOW_DISK_PCT}" ]; then
    echo "Disk is ${used}% used on $(hostname), $(free_gb)GB free; pruning all unused images and the Go build and Homebrew caches"
    docker system prune -a --volumes --force || true
    go clean -cache || true
    if [ "${os}" = "darwin" ]; then
        brew cleanup --prune=all -s || true
    fi
fi
provider_fstrim "${DOCKER_TYPE:-}" || true
host_disk_cleanup

# Update all images that could have changed
# Untagged images show as <none>, which docker pull rejects as an invalid reference.
( docker images --format '{{.Repository}}:{{.Tag}}' | grep -E 'ddev|traefik|postgres' | grep -v '<none>' | xargs -L1 docker pull ) || true

# homebrew sometimes removes /usr/local/etc/my.cnf.d
if command -v brew >/dev/null; then
  mkdir -p "$(brew --prefix)/etc/my.cnf.d"
fi
