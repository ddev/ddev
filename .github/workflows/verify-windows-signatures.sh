#!/usr/bin/env bash
# Checks that every Windows executable in a release, including the copies
# packed in the installers, has a valid Authenticode signature from the
# DDEV Foundation certificate with an RFC 3161 timestamp. Uses osslsigncode
# and 7-Zip, so it runs on Linux or macOS. BIN_DIR defaults to .gotmp/bin.
set -eu -o pipefail

BIN_DIR=${BIN_DIR:-.gotmp/bin}
sevenzip=$(command -v 7zz || command -v 7z)
failed=0

check() {
  local f=$1 name=${2:-$1} out=""
  # osslsigncode fetches CRLs, so retry a network failure before judging.
  for _ in 1 2 3; do
    out=$(osslsigncode verify -in "${f}" 2>&1) || true
    if grep -q '^Signature verification: ok' <<<"${out}"; then break; fi
    sleep 5
  done
  if ! grep -q '^Signature verification: ok' <<<"${out}"; then
    echo "FAIL ${name}: signature missing or invalid"
    echo "${out}" | tail -5
    failed=1
  elif ! grep -q 'Subject: CN=DDEV Foundation,' <<<"${out}"; then
    echo "FAIL ${name}: not signed by DDEV Foundation"
    failed=1
  elif ! grep -q 'Timestamp time:' <<<"${out}"; then
    echo "FAIL ${name}: signature has no timestamp"
    failed=1
  else
    echo "ok   ${name}"
  fi
}

shopt -s nullglob
files=("${BIN_DIR}"/windows_*/*.exe "${BIN_DIR}"/wsl_*/*.exe)
if [ ${#files[@]} -eq 0 ]; then echo "No Windows executables found in ${BIN_DIR}"; exit 1; fi

extract_dir=$(mktemp -d)
trap 'rm -rf "${extract_dir}"' EXIT
for f in "${files[@]}"; do
  check "${f}"
  case "${f}" in
    *_installer.exe)
      dest="${extract_dir}/$(basename "${f}" .exe)"
      "${sevenzip}" x -y -o"${dest}" "${f}" >/dev/null
      while IFS= read -r -d '' inner; do check "${inner}" "${f} -> ${inner#"${dest}/"}"; done < <(find "${dest}" -iname '*.exe' -print0)
      ;;
  esac
done

if [ "${failed}" != "0" ]; then echo "Windows signature verification failed"; exit 1; fi
echo "All Windows signatures verified"
