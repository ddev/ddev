#!/usr/bin/env bash
# Checks that each given macOS binary, app bundle, or zipped app has a valid
# Developer ID signature from the DDEV Foundation with a secure timestamp and
# the hardened runtime, and that Gatekeeper accepts it as notarized.
# Set SKIP_NOTARIZATION_CHECK=true for builds that skip notarization.
# Usage: verify-macos-signatures.sh <file>...
set -eu -o pipefail

AUTHORITY="Authority=Developer ID Application: DDEV Foundation (9HQ298V2BW)"
failed=0

check() {
  local f=$1 name=${2:-$1} info assess type=install
  if [[ "${f}" == *.app ]]; then type=execute; fi
  if ! codesign --verify --deep --strict "${f}"; then
    echo "FAIL ${name}: signature missing or invalid"
    failed=1
    return
  fi
  info=$(codesign -dvv "${f}" 2>&1)
  if ! grep -qF "${AUTHORITY}" <<<"${info}"; then
    echo "FAIL ${name}: not signed by the DDEV Foundation Developer ID"
    failed=1
  elif ! grep -q '^Timestamp=' <<<"${info}"; then
    echo "FAIL ${name}: signature has no secure timestamp"
    failed=1
  elif ! grep -q 'flags=.*(runtime)' <<<"${info}"; then
    echo "FAIL ${name}: hardened runtime is not enabled"
    failed=1
  elif [ "${SKIP_NOTARIZATION_CHECK:-}" = "true" ]; then
    echo "ok   ${name} (notarization not checked)"
  else
    # Gatekeeper looks up the notarization ticket online; allow for delays.
    for _ in 1 2 3; do
      assess=$(spctl --assess -vv --type "${type}" "${f}" 2>&1) || true
      if grep -q 'source=Notarized Developer ID' <<<"${assess}"; then break; fi
      sleep 30
    done
    if grep -q 'source=Notarized Developer ID' <<<"${assess}"; then
      echo "ok   ${name}"
    else
      echo "FAIL ${name}: Gatekeeper does not accept it as notarized"
      echo "${assess}"
      failed=1
    fi
  fi
}

if [ $# -eq 0 ]; then echo "Usage: $0 <file>..."; exit 1; fi
extract_dir=$(mktemp -d)
trap 'rm -rf "${extract_dir}"' EXIT
for f in "$@"; do
  if [[ "${f}" == *.zip ]]; then
    dest="${extract_dir}/$(basename "${f}" .zip)"
    ditto -x -k "${f}" "${dest}"
    for app in "${dest}"/*.app; do check "${app}" "${f} -> $(basename "${app}")"; done
  else
    check "${f}"
  fi
done

if [ "${failed}" != "0" ]; then echo "macOS signature verification failed"; exit 1; fi
echo "All macOS signatures verified"
