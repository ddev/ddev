#!/usr/bin/env bash
# Disk-space helpers shared by testbot_maintenance.sh (every job) and
# testbot_disk_cleanup.sh (the scheduled sweep of every provider on a macOS
# testbot). Source, don't execute.

# shellcheck source=lib-diag.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib-diag.sh"

# At or above this percentage used, testbot_maintenance.sh prunes all unused
# images and the Go build cache instead of only dangling images. It sits below
# the Icinga disk warning (DISK_WARN_PCT, 80) so that a testbot under heavy
# testing gets pruned before it crosses the warning, not just after.
LOW_DISK_PCT=${LOW_DISK_PCT:-75}

# free_gb prints the GB available on the filesystem holding $1, default $HOME.
function free_gb {
  df -k "${1:-$HOME}" | awk 'NR==2 {print int($4/1048576)}'
}

# used_pct prints the percentage used of the filesystem holding $1, default
# $HOME, computed as icinga/testbot_icinga_push.sh does: on APFS, df's own
# Capacity column counts the other volumes' space as free and reads lower.
function used_pct {
  df -k "${1:-$HOME}" | awk 'NR==2 {printf "%d", $3 * 100 / ($3 + $4)}'
}

# provider_fstrim returns blocks freed inside a provider's VM to the host;
# without it the VM's sparse disk file stays at its high-water mark.
# OrbStack and Docker Desktop trim on their own. stdin is /dev/null because
# under gtimeout, a VM shell that touches the terminal stops until the timeout.
# A VM that stops answering, such as one waiting on a macOS privacy prompt,
# would otherwise hang the whole maintenance run.
function provider_fstrim {
  local -a cmd
  case "${1:-}" in
    colima_vz) cmd=(colima ssh -p vz -- sudo fstrim -av) ;;
    lima) cmd=(limactl shell lima-vz sudo fstrim -av) ;;
    # Rancher Desktop's Alpine VM has BusyBox fstrim, which has no -a.
    rancher-desktop) cmd=("${HOME}/.rd/bin/rdctl" shell sudo sh -c 'for m in $(awk "\$3 ~ /^(ext4|xfs|btrfs)\$/ {print \$2}" /proc/mounts); do fstrim -v "$m"; done') ;;
    podman-rootless) cmd=(podman machine ssh 'sudo fstrim -av') ;;
    *) return 0 ;;
  esac
  local rc=0
  bounded 2m "${cmd[@]}" </dev/null || rc=$?
  if [ "${rc}" != 0 ]; then
    echo "fstrim in the ${1} VM $(describe_rc "${rc}" 2m)"
    macos_privacy_prompts
  fi
  return "${rc}"
}

# host_disk_cleanup removes host-side leftovers that no test needs.
function host_disk_cleanup {
  # Mutagen keeps a cache per sync session; with no sessions left, they are orphans.
  local mutagen_dir
  for mutagen_dir in ~/.ddev_mutagen_data_directory ~/.ddev/mutagen_data; do
    if [ -d "${mutagen_dir}/caches" ] && [ -z "$(ls -A "${mutagen_dir}/sessions" 2>/dev/null)" ]; then
      echo "Removing orphaned Mutagen caches in ${mutagen_dir}/caches"
      rm -rf "${mutagen_dir}/caches"
    fi
  done
  # buildx writes a client-side ref file per build, which `docker buildx prune`
  # does not touch. Remove them all: no test reads them, and stat-ing 100k of
  # them for -mtime under Git Bash on Windows outlasted the maintenance timeout.
  rm -rf ~/.docker/buildx/refs
}
