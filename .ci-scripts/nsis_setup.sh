#!/usr/bin/env bash

# Set up NSIS and the plugins the DDEV Windows installer needs.
# $1 is the NSIS directory, the one holding Stubs, Plugins and Include.
#
# If that directory has no NSIS yet (no Stubs), NSIS is installed into it
# first, the same version as the makensis on the PATH so the stubs match the
# compiler, or NSIS_DEFAULT_VERSION if there's no makensis. If it already has
# NSIS, that is left alone and only the plugins are installed or updated, so
# the script can be run again on a build machine to pick up new plugin
# releases, such as a new EnVar.
set -eu -o pipefail

NSIS_DEFAULT_VERSION=3.13

if [ $# -lt 1 ] || [ -z "$1" ]; then
  echo "first arg must be the NSIS_HOME"
  echo "For example nsis_setup.sh /usr/share/nsis"
  echo "For example nsis_setup.sh /usr/local/share/nsis"
  echo "For example, nsis_setup.sh /opt/homebrew/share/nsis"
  echo "For example, nsis_setup.sh /home/linuxbrew/.linuxbrew/Cellar/makensis/3.08/share/nsis"
  echo "For example, nsis_setup.sh /c/ProgramData/Chocolatey/lib/nsis"
  echo 'For example, nsis_setup.sh "/c/Program Files (x86)/NSIS"'
  exit 1
fi
NSIS_HOME=$1

# Elevate only when NSIS_HOME, or the nearest existing directory above it,
# can't be written as the current user. This tries a write rather than using
# `test -w`, which on Git Bash reports "C:\Program Files (x86)" as writable
# from a shell that isn't elevated.
writable_dir=${NSIS_HOME}
while [ ! -d "${writable_dir}" ]; do writable_dir=$(dirname "${writable_dir}"); done
probe="${writable_dir}/.nsis_setup_write_test.$$"
SUDO=""
if touch "${probe}" 2>/dev/null; then
  rm -f "${probe}"
else
  SUDO=sudo
  if [ "$OSTYPE" = "msys" ]; then SUDO=gsudo; fi
fi

tmpdir=$(mktemp -d)
trap 'rm -rf "${tmpdir}"' EXIT

# Download a zip and unzip it into a directory.
# $1: URL, $2: target directory
install_zip() {
  local zip="${tmpdir}/download.zip"
  curl -sfL -o "${zip}" "$1"
  $SUDO unzip -q -o -d "$2" "${zip}"
  rm -f "${zip}"
}

if [ -d "${NSIS_HOME}/Stubs" ]; then
  echo "NSIS already installed in ${NSIS_HOME}, leaving it as it is and only updating plugins"
else
  NSIS_VERSION=${NSIS_DEFAULT_VERSION}
  if command -v makensis >/dev/null 2>&1; then
    # makensis -VERSION prints e.g. "v3.11"; Debian builds may add "-1".
    NSIS_VERSION=$(makensis -VERSION | sed -e 's/^v//' -e 's/-.*$//')
  fi
  echo "Installing NSIS ${NSIS_VERSION} into ${NSIS_HOME}"
  curl -sfL -o "${tmpdir}/nsis.zip" "https://sourceforge.net/projects/nsis/files/NSIS%203/${NSIS_VERSION}/nsis-${NSIS_VERSION}.zip/download"
  unzip -q -o -d "${tmpdir}/nsis" "${tmpdir}/nsis.zip"
  $SUDO mkdir -p "${NSIS_HOME}"
  $SUDO cp -R "${tmpdir}/nsis/nsis-${NSIS_VERSION}/." "${NSIS_HOME}/"
fi

install_zip https://github.com/ddev/EnVar/releases/latest/download/EnVar-Plugin.zip "${NSIS_HOME}"
install_zip https://github.com/ddev/NSIS-INetC-plugin/releases/latest/download/INetC.zip "${NSIS_HOME}/Plugins"
install_zip https://nsis.sourceforge.io/mediawiki/images/0/0f/ExecDos.zip "${NSIS_HOME}"
install_zip https://nsis.sourceforge.io/mediawiki/images/8/88/NsUnzip.zip "${NSIS_HOME}/Plugins/x86-unicode"
install_zip https://nsis.sourceforge.io/mediawiki/images/5/5a/NSISunzU.zip "${NSIS_HOME}/Plugins/x86-unicode"
$SUDO cp "${NSIS_HOME}/Plugins/x86-unicode/NSISunzU/Plugin unicode/nsisunz.dll" "${NSIS_HOME}/Plugins/x86-unicode"

echo "NSIS plugins installed in ${NSIS_HOME}"
