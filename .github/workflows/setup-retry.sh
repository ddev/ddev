# shellcheck shell=bash
# Download helpers for linux-setup.sh and wsl2-setup.sh.

curl_retry() {
  curl -fsSL --retry 5 --retry-delay 5 --retry-all-errors "$@"
}

# Mirrors mid-sync serve stale indexes, so every try updates first.
apt_retry() {
  local try
  for try in 1 2 3 4 5; do
    if sudo apt-get update -qq >/dev/null &&
      sudo DEBIAN_FRONTEND=noninteractive apt-get "$@" -qq -y >/dev/null; then
      return
    fi
    echo "apt-get $1 failed, try ${try} of 5" >&2
    ((try == 5)) || sleep $((try * 10))
  done
  return 1
}
