#!/usr/bin/env bash

# Sets up a fresh Ubuntu 26.04 WSL2 distro (wsl --install Ubuntu) as a Buildkite test runner.
# Run it as root inside the distro, for example from PowerShell:
#   wsl -d Ubuntu -u root -e env BUILDKITE_DOCKER_TYPE=wsl2 BUILDKITE_AGENT_TOKEN=<token> bash wsl2-test-runner-setup.sh
#
# REQUIRED: BUILDKITE_DOCKER_TYPE (wsl2 for docker-ce, dockerforwindows for Docker Desktop)
# REQUIRED: BUILDKITE_AGENT_TOKEN, unless TESTBOT_BACKUP holds an agent config
# OPTIONAL: TESTBOT_BACKUP, a tarball written by `wsl2-test-runner-setup.sh backup <file>`
#           on the distro this one replaces. It restores the agent token, the
#           wsl.conf hostname, the icinga2 node config and certificates, and ngrok's config.
# OPTIONAL: TESTBOT_HOSTNAME, a distro hostname that differs from the Windows computer name
# OPTIONAL: NGROK_TOKEN
#
# It is safe to run again on the same distro.

set -eu -o pipefail

if [ "$(id -u)" != 0 ]; then
  echo "Run this as root: wsl -d Ubuntu -u root -e bash $0" >&2
  exit 1
fi

backup_paths="etc/buildkite-agent/buildkite-agent.cfg etc/wsl.conf etc/icinga2 var/lib/icinga2/certs
var/lib/buildkite-agent/.config/ngrok var/lib/buildkite-agent/.aws var/lib/buildkite-agent/.azure"

if [ "${1:-}" = "backup" ]; then
  out=${2:?usage: $0 backup <file.tgz>}
  paths=()
  for p in $backup_paths; do
    if [ -e "/$p" ] || [ -L "/$p" ]; then paths+=("$p"); fi
  done
  tar -czf "$out" -C / "${paths[@]}"
  echo "Saved to $out:"
  tar -tzf "$out" | grep -v '/$' | sed 's/^/  /'
  exit 0
fi

from_backup() {
  [ -n "${TESTBOT_BACKUP:-}" ] && tar -xzOf "$TESTBOT_BACKUP" "$1" 2>/dev/null
}

if [ -n "${TESTBOT_BACKUP:-}" ] && [ ! -s "$TESTBOT_BACKUP" ]; then
  echo "TESTBOT_BACKUP=$TESTBOT_BACKUP does not exist or is empty" >&2
  exit 1
fi
if [ -z "${BUILDKITE_AGENT_TOKEN:-}" ]; then
  BUILDKITE_AGENT_TOKEN=$(from_backup etc/buildkite-agent/buildkite-agent.cfg | sed -n 's/^token="\{0,1\}\([^"]*\)"\{0,1\}$/\1/p') || true
fi
if [ -z "${BUILDKITE_AGENT_TOKEN:-}" ]; then
  echo "BUILDKITE_AGENT_TOKEN must be set, or TESTBOT_BACKUP must hold an agent config" >&2
  exit 1
fi
if [ -z "${TESTBOT_HOSTNAME:-}" ]; then
  TESTBOT_HOSTNAME=$(from_backup etc/wsl.conf | sed -n 's/^hostname *= *//p') || true
fi

# docker-ce-inside-WSL2 runners use Mirrored networking (os=wsl2-mirrored),
# Docker Desktop runners the default NAT networking (os=wsl2).
case "${BUILDKITE_DOCKER_TYPE:-}" in
  wsl2) buildkite_os=wsl2-mirrored ;;
  dockerforwindows) buildkite_os=wsl2 ;;
  *) echo "BUILDKITE_DOCKER_TYPE must be wsl2 or dockerforwindows" >&2 && exit 2 ;;
esac

if [ ! -d /run/systemd/system ]; then
  printf '[boot]\nsystemd=true\n' > /etc/wsl.conf
  echo "systemd isn't running. Run 'wsl --terminate Ubuntu' in Windows, then run this again." >&2
  exit 1
fi

user=buildkite-agent
home=/var/lib/buildkite-agent
testbot=${TESTBOT_HOSTNAME:-$(hostname)}
export DEBIAN_FRONTEND=noninteractive
export PATH="$PATH:/mnt/c/Windows/System32:/mnt/c/Windows/System32/WindowsPowerShell/v1.0"
as_user() { sudo -u "$user" -H "$@"; }

set -x

# The agent runs as the distro's default user, so jobs and an interactive shell
# share one home directory.
if ! id "$user" >/dev/null 2>&1; then
  uid_opt=()
  getent passwd 1000 >/dev/null || uid_opt=(--uid 1000)
  useradd --create-home --home-dir "$home" --shell /bin/bash --user-group --groups adm,sudo "${uid_opt[@]}" "$user"
fi
echo "ALL ALL=NOPASSWD: ALL" > /etc/sudoers.d/all && chmod 440 /etc/sudoers.d/all
{
  printf '[boot]\nsystemd=true\n\n[user]\ndefault=%s\n' "$user"
  if [ -n "${TESTBOT_HOSTNAME:-}" ]; then printf '\n[network]\nhostname=%s\n' "$TESTBOT_HOSTNAME"; fi
} > /etc/wsl.conf

echo "postfix postfix/main_mailer_type select No configuration" | debconf-set-selections
# Finishes a package install that an earlier, interrupted run left half done.
dpkg --configure -a
apt-get update -qq && apt-get upgrade -qq -y >/dev/null
apt-get install -qq -y apt-transport-https autojump bats build-essential ca-certificates ccache clang curl dirmngr etckeeper expect git gnupg htop icinga2 jq libcurl4-gnutls-dev libnss3-tools lsb-release mariadb-client mkcert monitoring-plugins-contrib monitoring-plugins ncdu net-tools postgresql-client unzip vim xdg-utils zip >/dev/null

# Chrome's libraries, for the Puppeteer perf tests
apt-get install -qq -y libatk1.0-0t64 libatk-bridge2.0-0t64 libcups2t64 libasound2t64 libxkbcommon0 libgbm1 libx11-6 libxext6 libxcb1 libcairo2 libpango-1.0-0 libxcomposite1 libxdamage1 libxfixes3 libxrandr2 libatspi2.0-0t64 >/dev/null

# Node.js 22 from Ubuntu 26.04, matching the version perf-linux.yml uses
apt-get install -qq -y nodejs npm >/dev/null

if [ "$BUILDKITE_DOCKER_TYPE" = "wsl2" ]; then
  install -d -m 0755 /etc/apt/keyrings
  curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc && chmod a+r /etc/apt/keyrings/docker.asc
  # shellcheck disable=SC1091
  printf "Types: deb\nURIs: https://download.docker.com/linux/ubuntu\nSuites: %s\nComponents: stable\nSigned-By: /etc/apt/keyrings/docker.asc\n" "$(. /etc/os-release && echo "${UBUNTU_CODENAME:-$VERSION_CODENAME}")" > /etc/apt/sources.list.d/docker.sources
  apt-get update -qq && apt-get install -qq -y docker-ce docker-ce-cli containerd.io docker-compose-plugin >/dev/null
fi
groupadd -f docker
usermod -aG docker "$user"
usermod -aG docker nagios

snap wait system seed.loaded
snap install --classic go

curl -fsSL https://ngrok-agent.s3.amazonaws.com/ngrok.asc -o /etc/apt/trusted.gpg.d/ngrok.asc
echo "deb https://ngrok-agent.s3.amazonaws.com bookworm main" > /etc/apt/sources.list.d/ngrok.list

curl -fsSL https://packages.ddev.com/public/gpg.key -o /etc/apt/keyrings/ddev.asc && chmod a+r /etc/apt/keyrings/ddev.asc
printf 'Types: deb\nURIs: https://packages.ddev.com/public/deb/ubuntu\nSuites: stable\nComponents: main\nSigned-By: /etc/apt/keyrings/ddev.asc\n' > /etc/apt/sources.list.d/ddev.sources

curl -fsSL https://keys.openpgp.org/vks/v1/by-fingerprint/32A37959C2FA5C3C99EFBC32A79206696452D198 | gpg --batch --yes --dearmor -o /usr/share/keyrings/buildkite-agent-archive-keyring.gpg
echo "deb [signed-by=/usr/share/keyrings/buildkite-agent-archive-keyring.gpg] https://apt.buildkite.com/buildkite-agent stable main" > /etc/apt/sources.list.d/buildkite-agent.list

apt-get update -qq && apt-get install -qq -y ngrok ddev ddev-wsl2 buildkite-agent >/dev/null

set +x
cfg=/etc/buildkite-agent/buildkite-agent.cfg
set_cfg() {
  sed -i "/^$1=/d" "$cfg"
  echo "$1=$2" >> "$cfg"
}
set_cfg token "\"$BUILDKITE_AGENT_TOKEN\""
set -x
set_cfg name '"%hostname-%spawn"'
set_cfg tags "\"os=${buildkite_os},architecture=amd64,dockertype=${BUILDKITE_DOCKER_TYPE},testbot=${testbot}\""
set_cfg git-mirrors-path '"/var/lib/buildkite-agent/git-mirrors"'
# Weekly reboot, see https://github.com/ddev/ddev/issues/9126
set_cfg disconnect-after-uptime 604800

# systemd doesn't pass WSLENV on to the agent, so each job reads CAROOT from
# the Windows registry.
mkdir -p /etc/buildkite-agent/hooks
cat > /etc/buildkite-agent/hooks/environment <<'EOF'
#!/bin/bash
export PATH="$PATH:/mnt/c/Windows/System32:/mnt/c/Windows/System32/WindowsPowerShell/v1.0"
if command -v powershell.exe >/dev/null 2>&1 && [ -z "${CAROOT:-}" ]; then
  WIN_CAROOT=$(powershell.exe -NoProfile -NonInteractive -Command \
    "[System.Environment]::GetEnvironmentVariable('CAROOT', 'User')" 2>/dev/null | tr -d '\r\n')
  if [ -n "$WIN_CAROOT" ]; then
    export CAROOT=$(wslpath "$WIN_CAROOT")
  fi
fi
EOF
cat > /etc/buildkite-agent/hooks/agent-shutdown <<'EOF'
#!/bin/bash
[ -f "$HOME/.no-auto-reboot" ] && exit 0
up=$(cut -d. -f1 /proc/uptime)
if [ "$up" -gt 518400 ]; then
  logger -t buildkite "agent retired after uptime limit; rebooting Windows"
  /mnt/c/Windows/System32/shutdown.exe /r /t 30 /c "buildkite: weekly reboot"
fi
EOF
chmod +x /etc/buildkite-agent/hooks/environment /etc/buildkite-agent/hooks/agent-shutdown
chown -R "$user:$user" /etc/buildkite-agent
systemctl enable buildkite-agent icinga2
if [ "$BUILDKITE_DOCKER_TYPE" = "wsl2" ]; then systemctl enable docker; fi

if [ -n "${TESTBOT_BACKUP:-}" ]; then
  for p in etc/icinga2 var/lib/icinga2/certs; do
    if tar -tzf "$TESTBOT_BACKUP" "$p" >/dev/null 2>&1; then
      rm -rf "/${p:?}" && tar -xzf "$TESTBOT_BACKUP" -C / "$p"
      chown -R nagios:nagios "/$p"
    fi
  done
  for p in .config/ngrok .aws .azure; do
    tar -xzf "$TESTBOT_BACKUP" -C / "${home#/}/$p" 2>/dev/null || true
  done
  if [ -d "$home/.config" ]; then chown -R "$user:$user" "$home/.config"; fi
fi

# Homebrew provides gotestsum; testbot_maintenance.sh keeps it installed.
if [ ! -x /home/linuxbrew/.linuxbrew/bin/brew ]; then
  curl -fsSL https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh -o /tmp/brew-install.sh
  as_user env NONINTERACTIVE=1 bash /tmp/brew-install.sh >/dev/null
  rm -f /tmp/brew-install.sh
fi
as_user /home/linuxbrew/.linuxbrew/bin/brew install -q gotestsum

as_user git config --global --get-all safe.directory | grep -qx '\*' || as_user git config --global --add safe.directory '*'
grep -qs '^capath=' "$home/.curlrc" || as_user sh -c "echo capath=/etc/ssl/certs/ >> $home/.curlrc"
# Ubuntu's .bashrc stops early in a non-interactive shell, so the PATH goes here.
# shellcheck disable=SC2016
grep -qs 'linuxbrew' "$home/.bash_profile" || printf 'eval "$(/home/linuxbrew/.linuxbrew/bin/brew shellenv bash)"\nexport PATH=~/bin:$PATH\n[ -f ~/.bashrc ] && . ~/.bashrc\n' >> "$home/.bash_profile"
chown "$user:$user" "$home/.bash_profile"

if [ -n "${NGROK_TOKEN:-}" ]; then
  set +x
  as_user ngrok config add-authtoken "$NGROK_TOKEN"
  set -x
fi

# mkcert -install must use the Windows CAROOT, so Windows and Linux trust the same CA.
WIN_CAROOT=$(powershell.exe -NoProfile -NonInteractive -Command \
  "[System.Environment]::GetEnvironmentVariable('CAROOT', 'User')" 2>/dev/null | tr -d '\r\n') || true
if [ -n "$WIN_CAROOT" ]; then
  as_user env CAROOT="$(wslpath "$WIN_CAROOT")" mkcert -install
else
  echo "WARNING: CAROOT isn't set in Windows. Set it up in Windows first, then run this again." >&2
fi

# Ubuntu's first-launch prompt would create a user that already exists, and
# while it waits for an answer, every other launch of the distro waits too.
powershell.exe -NoProfile -NonInteractive -Command "Get-ChildItem HKCU:\\Software\\Microsoft\\Windows\\CurrentVersion\\Lxss | Where-Object { (Get-ItemProperty \$_.PSPath).DistributionName -eq '${WSL_DISTRO_NAME:-Ubuntu}' } | Set-ItemProperty -Name RunOOBE -Value 0"

if [ ! -d "$home/workspace/ddev" ]; then
  as_user mkdir -p "$home/workspace"
  as_user git clone -q -o upstream https://github.com/ddev/ddev "$home/workspace/ddev"
fi

set +x
echo "Done. Restart the distro with 'wsl --terminate Ubuntu' in Windows to apply /etc/wsl.conf and start the agent."
