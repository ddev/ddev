#!/usr/bin/env bash
# Failure reporting for the Buildkite startup scripts (test.sh, perf.sh,
# lib-provider.sh, sanetestbot.sh), so a failed or timed-out startup says
# which step failed, how, and what the Docker provider looked like at the
# time, instead of a bare "exit status 124". Source, don't execute.

if [ -z "${TIMEOUT:-}" ]; then
  if command -v gtimeout >/dev/null 2>&1; then
    TIMEOUT="gtimeout"
  elif command -v timeout >/dev/null 2>&1; then
    TIMEOUT="timeout"
  fi
fi

# bounded <limit> <command> [args...] runs an executable (not a shell
# function) for at most <limit>, such as 30s or 5m, and exits 124 when the
# limit is hit. A command that ignores SIGTERM is killed 10s later.
function bounded {
  local limit=$1
  shift
  if [ -n "${TIMEOUT:-}" ]; then
    ${TIMEOUT} -k 10s "${limit}" "$@"
  else
    "$@"
  fi
}

# describe_rc <rc> <limit> prints how a bounded command ended.
function describe_rc {
  case "$1" in
    124) echo "timed out after $2" ;;
    137) echo "was killed after ignoring SIGTERM at its $2 limit" ;;
    *) echo "exited with status $1" ;;
  esac
}

# quote_cmd prints a command the way a shell would read it back.
function quote_cmd {
  printf '%q ' "$@" | sed 's/ $//'
}

# diag_cmd <limit> <command> [args...] prints a command and its output for a
# diagnostics report. It never fails, and a hung daemon can only stall it
# for <limit>.
function diag_cmd {
  local limit=$1 rc=0
  shift
  echo "\$ $(quote_cmd "$@")"
  bounded "${limit}" "$@" </dev/null 2>&1 || rc=$?
  if [ "${rc}" != 0 ]; then
    echo "($(describe_rc "${rc}" "${limit}"))"
  fi
}

# macos_privacy_prompt_list <window> prints one tab-separated line per macOS
# privacy (TCC) prompt shown in the last <window>, such as 15m: "waiting" or
# "answered", the app, and the permission it asked for. A prompt is waiting
# while tccd has logged no AUTHREQ_RESULT for its msgID.
#
# tccd logs each request as several lines that share a msgID: AUTHREQ_CTX
# names the service, AUTHREQ_SUBJECT the app, and AUTHREQ_PROMPTING and
# AUTHREQ_RESULT follow. Older macOS versions also put the service and a
# "subject=Sub:{...}" on the PROMPTING line; macOS 27 logs "subject=/path" on
# the SUBJECT line instead, so the lines are joined by msgID.
#
# log show reads the whole window, which takes about 2s per hour of log, so
# keep the window short.
function macos_privacy_prompt_list {
  [ "$(uname -s)" = "Darwin" ] || return 0
  local window=${1:-15m}
  bounded 60s log show --last "${window}" --style compact \
    --predicate 'subsystem == "com.apple.TCC" AND eventMessage BEGINSWITH "AUTHREQ_"' 2>/dev/null |
    awk '
      function field(name,    v) {
        if (!match($0, name "=[^,]+")) return ""
        v = substr($0, RSTART + length(name) + 1, RLENGTH - length(name) - 1)
        if (v ~ /^Sub:\{/ && match($0, /Sub:\{[^}]+\}/)) v = substr($0, RSTART + 5, RLENGTH - 6)
        return v
      }
      {
        if (!match($0, /msgID=[0-9.]+/)) next
        id = substr($0, RSTART + 6, RLENGTH - 6)
      }
      /AUTHREQ_CTX:/ { s = field("service"); if (s != "") svc[id] = s }
      /AUTHREQ_SUBJECT:/ { s = field("subject"); if (s != "") subj[id] = s }
      /AUTHREQ_PROMPTING:/ {
        if (!(id in prompted)) { prompted[id] = 1; order[++n] = id }
        s = field("service"); if (s != "") svc[id] = s
        s = field("subject"); if (s != "") subj[id] = s
      }
      /AUTHREQ_RESULT:/ { if (id in prompted) answered[id] = 1 }
      END {
        for (i = 1; i <= n; i++) {
          id = order[i]
          s = svc[id]; sub(/^kTCCService/, "", s)
          if (s == "SystemPolicyAllFiles") s = "Full Disk Access"
          else if (s == "SystemPolicyNetworkVolumes") s = "files on a network volume"
          else if (s == "SystemPolicyRemovableVolumes") s = "files on a removable volume"
          else if (s == "SystemPolicyDesktopFolder") s = "the Desktop folder"
          else if (s == "SystemPolicyDocumentsFolder") s = "the Documents folder"
          else if (s == "SystemPolicyDownloadsFolder") s = "the Downloads folder"
          else if (s == "") s = "an unknown permission"
          a = subj[id]; if (a == "") a = "an unknown app"
          printf "%s\t%s\t%s\n", (id in answered) ? "answered" : "waiting", a, s
        }
      }' | sort -u || true
}

# macos_local_network_blocks <window> prints how many times macOS checked the
# Local Network permission of Apple Container's port forwarder in the last
# <window>. It logs that check only while the permission isn't granted, and
# then every published port resets. TCC doesn't handle Local Network, so
# macos_privacy_prompt_list doesn't see it.
function macos_local_network_blocks {
  [ "$(uname -s)" = "Darwin" ] || { echo 0; return 0; }
  # The log process is excluded because it logs its own arguments.
  bounded 60s log show --last "${1:-15m}" --style compact \
    --predicate 'process != "log" AND eventMessage CONTAINS "LocalNetwork: found bundle id com.apple.container.container-runtime-linux"' 2>/dev/null |
    grep -c 'LocalNetwork: found bundle id' || true
}

# macos_privacy_prompts reports macOS privacy (TCC) prompts from the last 15
# minutes. An unanswered prompt, such as Rancher Desktop asking to access
# files on a network volume, blocks the VM's file sharing until someone
# clicks Allow on the testbot, so docker commands that touch host files hang.
function macos_privacy_prompts {
  [ "$(uname -s)" = "Darwin" ] || return 0
  local prompts
  prompts=$(macos_privacy_prompt_list 15m | awk -F'\t' '{ printf "%s: %s asked for %s\n", $1, $2, $3 }')
  if [ -n "${prompts}" ]; then
    echo "macOS privacy prompts on $(hostname) in the last 15 minutes:"
    echo "${prompts}"
    echo "A waiting prompt stays on the testbot's screen until someone clicks Allow there,"
    echo "or grants the app the permission in System Settings > Privacy & Security."
  fi
}

# docker_diagnostics prints the state of the Docker provider and the host.
# The privacy prompt check comes first, so it shows in the expanded section.
function docker_diagnostics {
  macos_privacy_prompts
  echo "--- Diagnostics at $(date) on $(hostname): DOCKER_TYPE=${DOCKER_TYPE:-notset} DOCKER_CONTEXT=${DOCKER_CONTEXT:-notset}"
  diag_cmd 20s docker context ls
  diag_cmd 20s docker version
  diag_cmd 20s docker ps -a
  diag_cmd 30s docker info
  # The provider's own view, which can show a VM that is up behind a docker
  # socket that no longer answers.
  case "${DOCKER_TYPE:-}" in
    colima_vz) diag_cmd 20s colima status -p vz ;;
    lima) diag_cmd 20s limactl list ;;
    orbstack) diag_cmd 20s orb status ;;
    rancher-desktop)
      diag_cmd 20s "${HOME}/.rd/bin/rdctl" version
      diag_cmd 30s "${HOME}/.rd/bin/rdctl" shell sh -c 'uptime; docker ps -a'
      ;;
    podman-rootless) diag_cmd 20s podman machine list ;;
    socktainer) diag_cmd 20s container system status ;;
    kiri) diag_cmd 30s kiri doctor ;;
    docker-desktop | dockerforwindows | wsl2-docker-desktop) diag_cmd 20s docker desktop status ;;
  esac
  # A port already held by another provider makes `docker run -p 80:80` hang.
  if command -v lsof >/dev/null 2>&1; then
    diag_cmd 20s lsof -nP -iTCP:80 -iTCP:443 -sTCP:LISTEN
  fi
  diag_cmd 10s uptime
  diag_cmd 10s df -h "${HOME}"
}

# report_failure <description> <limit> <rc> [command...] opens an expanded
# Buildkite section naming what failed and the command that ran.
function report_failure {
  local what=$1 limit=$2 rc=$3
  shift 3
  echo "+++ FAILED: ${what} $(describe_rc "${rc}" "${limit}")"
  if [ $# -gt 0 ]; then
    echo "Command: $(quote_cmd "$@")"
  fi
}

# run_step <name> <limit> <command> [args...] runs a short check quietly. It
# prints one timestamped line when it passes; when it fails or times out it
# prints its output, as far as it got, and the diagnostics, and returns its
# exit status.
function run_step {
  local name=$1 limit=$2 rc=0 out start=${SECONDS}
  shift 2
  CURRENT_STEP=${name}
  out=$(bounded "${limit}" "$@" 2>&1) || rc=$?
  if [ "${rc}" = 0 ]; then
    echo "$(date '+%H:%M:%S') ok: ${name} ($((SECONDS - start))s)"
    return 0
  fi
  report_failure "${name}" "${limit}" "${rc}" "$@"
  echo "Output:"
  echo "${out:-(no output)}"
  docker_diagnostics
  return "${rc}"
}

# run_phase <name> <limit> <command> [args...] runs a long startup phase with
# its output streamed, and reports a failure or timeout the way run_step does.
function run_phase {
  local name=$1 limit=$2 rc=0 start=${SECONDS}
  shift 2
  CURRENT_PHASE=${name}
  bounded "${limit}" "$@" || rc=$?
  if [ "${rc}" = 0 ]; then
    echo "$(date '+%H:%M:%S') ${name} finished in $((SECONDS - start))s"
    return 0
  fi
  report_failure "${name}" "${limit}" "${rc}" "$@"
  docker_diagnostics
  return "${rc}"
}
