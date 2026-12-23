#!/usr/bin/env bash
# image-manifest.sh <image>
#
# Prints a sorted, diffable description of a ddev-webserver image: files, packages,
# PHP settings, tool versions, and image config. Diff two builds to see what a
# Dockerfile change did. Leaves out timestamps and files that change on every build.
# The container has no network, so tools can't check for updates.

set -o errexit
set -o nounset
set -o pipefail

if [ $# -ne 1 ]; then
  echo "Usage: $0 <image>" >&2
  exit 1
fi
image=$1

echo "### image config"
# Labels that record the build time or host change on every build.
docker image inspect "${image}" | jq -S '.[0].Config | {
    Env: (.Env // [] | sort),
    Cmd, Entrypoint, Healthcheck, User, WorkingDir, Shell, StopSignal,
    ExposedPorts, Volumes,
    Labels: (.Labels // {} | with_entries(select(.key | test("created|buildhost|build-info|revision|image-tag") | not)))
  }'

docker run --rm -i --network none --user root --entrypoint /bin/bash "${image}" -s <<'INNER'
set -o nounset
set -o pipefail
export LC_ALL=C

# Paths that differ on every build or come from the container runtime.
prune=(/proc /sys /dev /tmp /run/secrets /var/lib/apt/lists /var/cache/apt /var/log/apt)
skip_re='^/(\.dockerenv|etc/(hostname|hosts|resolv\.conf|ld\.so\.cache)|var/log/dpkg\.log|var/log/alternatives\.log|var/cache/debconf/[^/]*-old|var/cache/ldconfig/aux-cache|var/lib/dpkg/(status|diversions|statoverride)-old)$'
prune_args=()
for p in "${prune[@]}"; do
  prune_args+=(-path "$p" -prune -o)
done

echo "### files: path type mode owner group size [-> target]"
# Directory sizes depend on the filesystem, so only regular files show one.
find / "${prune_args[@]}" -printf '%p\t%y\t%#m\t%u\t%g\t%s\t%l\n' 2>/dev/null |
  SKIP_RE="${skip_re}" awk -F'\t' '$1 !~ ENVIRON["SKIP_RE"] {
      size = ($2 == "f") ? $6 : "-"
      line = $1 " " $2 " " $3 " " $4 " " $5 " " size
      if ($7 != "") line = line " -> " $7
      print line
    }' |
  sort

echo "### sha256 of regular files"
# Package scripts generate these with random or time-based content.
random_re='^/(etc/machine-id|etc/ssl/certs/ssl-cert-snakeoil\.pem|etc/ssl/private/ssl-cert-snakeoil\.key|var/cache/fontconfig/.*)$'
find / "${prune_args[@]}" -type f -print0 2>/dev/null |
  grep -zEv "${skip_re}" |
  grep -zEv "${random_re}" |
  xargs -0 sha256sum 2>/dev/null |
  sort -k2

echo "### file capabilities"
getcap -r / 2>/dev/null | grep -Ev '^/(proc|sys)/' | sort

echo "### dpkg packages"
dpkg-query -W -f '${Package} ${Version} ${Architecture}\n' | sort

echo "### dpkg statoverrides"
dpkg-statoverride --list | sort

echo "### alternatives"
update-alternatives --get-selections | sort

echo "### apache modules"
a2query -m 2>&1 | sort

echo "### locales"
locale -a | sort

for php in $(ls /usr/bin/php[0-9]* | sort); do
  v=${php#/usr/bin/php}
  echo "### php${v} -m"
  "${php}" -m 2>&1
  echo "### php${v} -i"
  # Build dates, the host name and request times change between runs.
  "${php}" -i 2>&1 | grep -Ev '^(Build Date|Start time|System|HOSTNAME|\$_SERVER\[.(HOSTNAME|REQUEST_TIME(_FLOAT)?).\]|\$_ENV\[.HOSTNAME.\]|REQUEST_TIME|Build System|Registered save handlers)' | sort
  for sapi in cli fpm apache2; do
    if [ -d "/etc/php/${v}/${sapi}" ]; then
      echo "### phpquery -v ${v} -s ${sapi} -M"
      phpquery -v "${v}" -s "${sapi}" -M 2>&1 | sort
    fi
  done
  if [ -x "/usr/sbin/php-fpm${v}" ]; then
    echo "### php-fpm${v} -tt"
    # The pool has no user, because FPM runs as the container's user.
    runuser -u www-data -- "/usr/sbin/php-fpm${v}" -tt 2>&1 | sed -E 's/^\[[^]]*\] //' | grep -v 'configuration file .* test is successful'
  fi
done

echo "### tool versions"
# lagoon has no version command that works without a config file, so the
# sha256 section above identifies it.
export HOME=/tmp/manifest-home
mkdir -p "${HOME}"
for cmd in node npm yarn gulp n composer yq xdebugctl mkcert mailpit phive terminus platform upsun lagoon lagoon-sync acli blackfire nginx apache2 mariadb psql sqlite3 /usr/local/mariadb-old/bin/mariadb; do
  path=$(command -v "${cmd}" 2>/dev/null) || { echo "${cmd}: not installed"; continue; }
  case "${cmd}" in
    lagoon) continue ;;
    nginx) out=$(nginx -v 2>&1) ;;
    apache2) out=$(apache2 -v 2>&1) ;;
    xdebugctl) out=$(xdebugctl -v 2>&1) ;;
    mailpit | blackfire) out=$(timeout 20 "${cmd}" version 2>&1) ;;
    *) out=$(timeout 20 "${cmd}" --version 2>&1) ;;
  esac
  # The first line, without terminal colors
  echo "${cmd} (${path}): $(echo "${out}" | sed 's/\x1b\[[0-9;?]*[A-Za-z]//g' | grep -v '^\s*$' | head -1)"
done
INNER
