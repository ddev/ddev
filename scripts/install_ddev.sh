#!/usr/bin/env bash

#ddev-generated
# Script to download and install DDEV, https://github.com/ddev/ddev
# Usage: install_ddev.sh or install_ddev.sh <version>

set -o errexit
set -o pipefail
set -o nounset

if [ ! -d /usr/local/bin ]; then echo 'using sudo to mkdir missing /usr/local/bin' && sudo mkdir -p /usr/local/bin; fi

DDEV_GITHUB_OWNER=${DDEV_GITHUB_OWNER:-ddev}
ARTIFACTS="ddev ddev-hostname mkcert"

TMPDIR=/tmp

RED='\033[31m'
GREEN='\033[32m'
YELLOW='\033[33m'
RESET='\033[0m'
OS=$(uname)
# On WSL2, `ddev gui` runs the Windows app, ddev-gui.exe, so the Linux app is
# not installed there. DDEV checks /proc/version the same way.
WSL2=false
if [[ "$OS" == "Linux" ]] && grep -q -- "-microsoft" /proc/version 2>/dev/null; then
  WSL2=true
fi
BINOWNER=$(ls -ld /usr/local/bin | awk '{print $3}')
USER=$(whoami)
SHACMD=""
FILEBASE=""

# semver_compare from https://gist.github.com/Ariel-Rodriguez/9e3c2163f4644d7a389759b224bfe7f3
semver_compare() {
  local version_a version_b pr_a pr_b
  # strip word "v" and extract first subset version (x.y.z from x.y.z-foo.n)
  version_a=$(echo "${1//v/}" | awk -F'-' '{print $1}')
  version_b=$(echo "${2//v/}" | awk -F'-' '{print $1}')

  if [ "$version_a" \= "$version_b" ]
  then
    # check for pre-release
    # extract pre-release (-foo.n from x.y.z-foo.n)
    pr_a=$(echo "$1" | awk -F'-' '{print $2}')
    pr_b=$(echo "$2" | awk -F'-' '{print $2}')

    ####
    # Return 0 when A is equal to B
    [ "$pr_a" \= "$pr_b" ] && echo 0 && return 0

    ####
    # Return 1

    # Case when A is not pre-release
    if [ -z "$pr_a" ]
    then
      echo 1 && return 0
    fi

    ####
    # Case when pre-release A exists and is greater than B's pre-release

    # extract numbers -rc.x --> x
    number_a=$(echo ${pr_a//[!0-9]/})
    number_b=$(echo ${pr_b//[!0-9]/})
    [ -z "${number_a}" ] && number_a=0
    [ -z "${number_b}" ] && number_b=0
    [ "$pr_a" \> "$pr_b" ] && [ -n "$pr_b" ] && echo 1 && return 0

    ####
    # Return -1 when A is lower than B
    echo -1 && return 0
  fi
  arr_version_a=(${version_a//./ })
  arr_version_b=(${version_b//./ })
  cursor=0
  # Iterate arrays from left to right and find the first difference
  while [ "$([ "${arr_version_a[$cursor]}" -eq "${arr_version_b[$cursor]}" ] && [ $cursor -lt ${#arr_version_a[@]} ] && echo true)" == true ]
  do
    cursor=$((cursor+1))
  done
  [ "${arr_version_a[$cursor]}" -gt "${arr_version_b[$cursor]}" ] && echo 1 || echo -1
}

if [[ $EUID -eq 0 ]]; then
  echo "This script must NOT be run with sudo/root. Please re-run without sudo." 1>&2
  exit 102
fi

unamearch=$(uname -m)
case ${unamearch} in
  x86_64) ARCH="amd64";
  ;;
  aarch64) ARCH="arm64";
  ;;
  arm64) ARCH="arm64"
  ;;
  *) printf "${RED}Sorry, your machine architecture ${unamearch} is not currently supported.\n${RESET}" && exit 106
  ;;
esac

LATEST_RELEASE=$(curl -fsSL -H 'Accept: application/json' https://github.com/${DDEV_GITHUB_OWNER}/ddev/releases/latest || (printf "${RED}Failed to get find latest release${RESET}\n" >/dev/stderr && exit 107))
# The releases are returned in the format {"id":3622206,"tag_name":"hello-1.0.0.11",...}, we have to extract the tag_name.
LATEST_VERSION=$(echo $LATEST_RELEASE | sed -e 's/.*"tag_name":"\([^"]*\)".*/\1/')

VERSION=$LATEST_VERSION
if [ $# -ge 1 ]; then
  VERSION=$1
fi
RELEASE_BASE_URL="https://github.com/${DDEV_GITHUB_OWNER}/ddev/releases/download/$VERSION"

if [[ "$OS" == "Darwin" ]]; then
    SHACMD="shasum -a 256 --ignore-missing"
    FILEBASE="ddev_macos"
elif [[ "$OS" == "Linux" ]]; then
    SHACMD="sha256sum --ignore-missing"
    FILEBASE="ddev_linux"
else
    printf "${RED}Sorry, this installer does not support your platform at this time.${RESET}\n"
    exit 1
fi


FILEBASE="${FILEBASE}-${ARCH}"

if ! docker --version >/dev/null 2>&1; then
    printf "${YELLOW}A docker provider is required for ddev. Please see https://docs.ddev.com/en/stable/users/install/docker-installation/.${RESET}\n"
fi

TARBALL="$FILEBASE.$VERSION.tar.gz"
OLD_CHECKSUM=$(semver_compare "${VERSION}" "v1.19.3")
SHAFILE=checksums.txt
if [ ${OLD_CHECKSUM} != 1 ]; then
  SHAFILE="$TARBALL.sha256.txt"
fi

curl -fsSL "$RELEASE_BASE_URL/$TARBALL" -o "${TMPDIR}/${TARBALL}" || (printf "${RED}Failed downloading $RELEASE_BASE_URL/$TARBALL${RESET}\n" && exit 108)
curl -fsSL "$RELEASE_BASE_URL/$SHAFILE" -o "${TMPDIR}/${SHAFILE}" || (printf "${RED}Failed downloading $RELEASE_BASE_URL/$SHAFILE${RESET}\n" && exit 109)

# On macOS the GUI app, DDEV.app, is a separate zip. Releases before the GUI
# have none, and checksums.txt lists it only when the release has it.
GUI_ZIP=""
if [[ "$OS" == "Darwin" ]] && grep -q " ddev-gui_macos-universal.${VERSION}.zip\$" "${TMPDIR}/${SHAFILE}"; then
  GUI_ZIP="ddev-gui_macos-universal.${VERSION}.zip"
  curl -fsSL "$RELEASE_BASE_URL/$GUI_ZIP" -o "${TMPDIR}/${GUI_ZIP}" || (printf "${RED}Failed downloading $RELEASE_BASE_URL/$GUI_ZIP${RESET}\n" && exit 110)
fi

cd $TMPDIR
rm -f ddev-gui com.ddev.gui.desktop com.ddev.gui.svg
$SHACMD -c "$SHAFILE"
tar -xzf $TARBALL
# Older releases, like v1.25.6, have no ddev-gui in the tarball.
if [[ "$WSL2" == "false" ]] && [ -f ddev-gui ]; then
  ARTIFACTS="${ARTIFACTS} ddev-gui"
fi

printf "${GREEN}Download verified. Ready to place ddev, ddev-hostname, and mkcert in your /usr/local/bin.${RESET}\n"

if command -v brew >/dev/null && brew info ddev >/dev/null 2>/dev/null ; then
  echo "Attempting to unlink any homebrew-installed ddev with 'brew unlink ddev'"
  brew unlink ddev >/dev/null 2>&1 || true
fi
if [ -L /usr/local/bin/ddev ] ; then
    printf "${RED}ddev already exists as a link in /usr/local/bin/ddev. Was it installed with homebrew?${RESET}\n"
    printf "${RED}Cowardly refusing to install over existing symlink${RESET}\n"
    exit 101
fi

SUDO=""
if [[ "$BINOWNER" != "$USER" ]]; then
  SUDO=sudo
fi
if [ ! -z "${SUDO}" ]; then
    printf "${YELLOW}Running \"sudo mv -f ${ARTIFACTS} /usr/local/bin/\" Please enter your password if prompted.${RESET}\n"
fi
for item in ${ARTIFACTS}; do
  if [ -f ${item} ]; then
    chmod +x ${item}
    ${SUDO} mv -f ${item} /usr/local/bin/
  fi
done

# The experimental GUI app. `ddev gui` looks for DDEV.app in /Applications,
# and for ddev-gui next to ddev.
if [ -n "${GUI_ZIP}" ]; then
  if command -v brew >/dev/null && brew list --cask ddev-gui >/dev/null 2>&1; then
    printf "${YELLOW}DDEV.app is installed by the Homebrew cask ddev-gui, so it was not replaced. Use 'brew trust ddev/ddev && brew upgrade --cask ddev-gui' to update it.${RESET}\n"
  else
    APPS_SUDO=""
    if [ ! -w /Applications ]; then
      APPS_SUDO=sudo
      printf "${YELLOW}Running \"sudo ditto\" to install DDEV.app in /Applications. Please enter your password if prompted.${RESET}\n"
    fi
    ${APPS_SUDO} rm -rf /Applications/DDEV.app
    # ditto keeps the app's code signature, which unzip can break.
    ${APPS_SUDO} ditto -x -k "${GUI_ZIP}" /Applications
    printf "${GREEN}Installed the experimental DDEV GUI app in /Applications/DDEV.app. Run \"ddev gui\" to open it.${RESET}\n"
  fi
  rm -f "${GUI_ZIP}"
elif [[ "$WSL2" == "false" ]] && [ -f /usr/local/bin/ddev-gui ] && [ -f com.ddev.gui.desktop ]; then
  # The menu entry and icon go in /usr/local/share, next to the binary, so
  # every user who can run the app also sees it in the app menu.
  apps_dir=/usr/local/share/applications
  icons_dir=/usr/local/share/icons/hicolor/scalable/apps
  SHARE_SUDO=""
  if ! mkdir -p "${apps_dir}" "${icons_dir}" 2>/dev/null || [ ! -w "${apps_dir}" ] || [ ! -w "${icons_dir}" ]; then
    SHARE_SUDO=sudo
    printf "${YELLOW}Running \"sudo\" to install the DDEV menu entry and icon in /usr/local/share. Please enter your password if prompted.${RESET}\n"
    sudo mkdir -p "${apps_dir}" "${icons_dir}"
  fi
  sed 's|^Exec=ddev-gui$|Exec=/usr/local/bin/ddev-gui|' com.ddev.gui.desktop | ${SHARE_SUDO} tee "${apps_dir}/com.ddev.gui.desktop" >/dev/null
  ${SHARE_SUDO} cp com.ddev.gui.svg "${icons_dir}/com.ddev.gui.svg"
  if command -v update-desktop-database >/dev/null; then
    ${SHARE_SUDO} update-desktop-database "${apps_dir}" >/dev/null 2>&1 || true
  fi
  printf "${GREEN}Installed the experimental DDEV GUI app as /usr/local/bin/ddev-gui. Run \"ddev gui\" or open DDEV from your desktop's app menu.${RESET}\n"

  missing_libs=$(ldd /usr/local/bin/ddev-gui 2>&1 | grep 'not found' || true)
  if [ -n "${missing_libs}" ]; then
    printf "${YELLOW}The DDEV GUI app needs glibc 2.38, GTK 4.14 and WebKitGTK 2.40 or later, and these are missing:\n%s\n" "${missing_libs}"
    printf "On Debian and Ubuntu: sudo apt-get install libgtk-4-1 libwebkitgtk-6.0-4\n"
    printf "On Fedora: sudo dnf install gtk4 webkitgtk6.0${RESET}\n"
  fi

  # Ubuntu 24.04 and later let only programs with an AppArmor profile create
  # the user namespaces that WebKitGTK's sandbox needs.
  if [ "$(cat /proc/sys/kernel/apparmor_restrict_unprivileged_userns 2>/dev/null)" = "1" ] && command -v apparmor_parser >/dev/null; then
    profile=/etc/apparmor.d/ddev-gui-usr-local
    printf "${YELLOW}Installing the AppArmor profile ${profile} so the GUI app can start its sandbox. Please enter your password if prompted.${RESET}\n"
    if printf 'abi <abi/4.0>,\ninclude <tunables/global>\n\nprofile ddev-gui-usr-local /usr/local/bin/ddev-gui flags=(unconfined) {\n  userns,\n}\n' | sudo tee "${profile}" >/dev/null; then
      sudo apparmor_parser -r "${profile}" || printf "${RED}Loading ${profile} failed; the GUI app may not start.${RESET}\n"
    else
      printf "${RED}Writing ${profile} failed; the GUI app may not start.${RESET}\n"
    fi
  fi
fi
rm -f ddev-gui com.ddev.gui.desktop com.ddev.gui.svg

if command -v brew >/dev/null ; then
    if [ -d "$(brew --prefix)/etc/bash_completion.d" ]; then
        bash_completion_dir=$(brew --prefix)/etc/bash_completion.d
        cp ddev_bash_completion.sh $bash_completion_dir/ddev
        printf "${GREEN}Installed ddev bash completions in $bash_completion_dir${RESET}\n"
        rm -f ddev_bash_completion.sh
    else
        printf "${YELLOW}Bash completion for ddev was not installed. You may manually install /tmp/ddev_bash_completion.sh in your bash_completion.d directory.${RESET}\n"
    fi

    if  [ -d "$(brew --prefix)/share/zsh-completions" ] && [ -f ddev_zsh_completion.sh ]; then
        zsh_completion_dir=$(brew --prefix)/share/zsh-completions
        cp ddev_zsh_completion.sh $zsh_completion_dir/_ddev
        printf "${GREEN}Installed ddev zsh completions in $zsh_completion_dir${RESET}\n"
        rm -f ddev_zsh_completion.sh
    else
        printf "${YELLOW}zsh completion for ddev was not installed. You may manually install ${TMPDIR}/ddev_zsh_completion.sh in your zsh-completions directory.${RESET}\n"
    fi
fi

rm -f "${TMPDIR}/${TARBALL}" "${TMPDIR}/${SHAFILE}"

if command -v mkcert >/dev/null; then
  printf "${YELLOW}Running mkcert -install, which may request your sudo password.'.${RESET}\n"
  mkcert -install
fi

hash -r

printf "${GREEN}ddev is now installed. Run \"ddev\" and \"ddev --version\" to verify your installation and see usage.${RESET}\n"
