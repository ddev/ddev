# syntax=docker/dockerfile:1
#
# Builds ddev-webserver and ddev-webserver-prod (the hardened image) on a shared
# ddev-webserver-base, with layers ordered from least to most often changed.
# See README.md for how to update tools and check the result.

# debian:trixie-slim, multi-arch index digest
ARG BASE_IMAGE=debian:trixie-slim@sha256:353279db7fe205451ab3aaf24621c31ce51c344b72fc8a1e9e8003dc03833747
ARG PHP_DEFAULT_VERSION="8.4"

### ---------------------------base-----------------------------------------
### The Debian base with the sury PHP repository, used by every other stage
FROM ${BASE_IMAGE} AS base
SHELL ["/bin/bash", "-eu", "-o", "pipefail", "-c"]
# Bump to rebuild against updated external package repositories.
ARG EXTERNAL_DEPENDENCIES_REFRESH=2026-09-25

# tzdata-legacy - to avoid issues with deprecated timezones
RUN <<'EOF'
    for item in dpkg-split dpkg-deb; do
        if [ ! -f /usr/sbin/$item ]; then ln -sf /usr/bin/$item /usr/sbin/$item; fi
    done
    for item in tar rm; do
        if [ ! -f /usr/sbin/$item ]; then ln -sf /bin/$item /usr/sbin/$item; fi
    done
    # Retry curl on transient network errors
    printf 'retry = 5\nretry-delay = 2\nretry-connrefused\nretry-all-errors\n' > /root/.curlrc
    echo "External dependency refresh: ${EXTERNAL_DEPENDENCIES_REFRESH}"
    apt-get -qq update
    apt-get -qq install --no-install-recommends --no-install-suggests -y \
        apt-transport-https \
        ca-certificates \
        bzip2 \
        curl \
        git \
        gnupg \
        lsb-release \
        procps \
        tzdata-legacy \
        wget
    curl -sSLo /tmp/debsuryorg-archive-keyring.deb https://packages.sury.org/debsuryorg-archive-keyring.deb
    dpkg -i /tmp/debsuryorg-archive-keyring.deb
    rm -f /tmp/debsuryorg-archive-keyring.deb
    printf "Types: deb\nURIs: https://packages.sury.org/php/\nSuites: $(lsb_release -sc)\nComponents: main\nSigned-By: /usr/share/keyrings/deb.sury.org-php.gpg\n" > /etc/apt/sources.list.d/php.sources
    apt-get -qq clean
    rm -rf /var/lib/apt/lists/*
EOF

COPY generic-files /
### -------------------------------END base---------------------------------------

### --------------------------download stages-------------------------------------
### Fetch pinned files and verify their checksums. Only /out of each stage is
### copied into the images.
FROM base AS downloader
COPY --chmod=755 <<'EOF' /usr/local/sbin/fetch-verified
#!/bin/bash
# fetch-verified <url> <destination> <sha256>
set -eu -o pipefail
mkdir -p "$(dirname "$2")"
curl -fsSL "$1" -o "$2"
echo "$3  $2" | sha256sum -c --quiet
EOF

# yq has its own stage because the OS package step needs it before the other tools
FROM downloader AS tools-yq
ARG TARGETARCH
ARG YQ_VERSION=v4.55.1
ARG YQ_SHA256_AMD64=6e92be74575f4a03255b0aff9f7fcba37071a26c955387d4f62ca21ed4e190e9
ARG YQ_SHA256_ARM64=69d0349df0e6b6bcedc7261d4672c09169505fbbbce277e4a20dcec8ee7580e9
RUN <<'EOF'
    sum=YQ_SHA256_${TARGETARCH^^}
    fetch-verified "https://github.com/mikefarah/yq/releases/download/${YQ_VERSION}/yq_linux_${TARGETARCH}" /out/usr/bin/yq "${!sum}"
    chmod 755 /out/usr/bin/yq
EOF

FROM downloader AS tools-base
ARG TARGETARCH
# xdebugctl has no versioned URL: update its checksums when upstream rebuilds it
ARG XDEBUGCTL_SHA256_AMD64=dbfe72bdb4e23e2245305b14cce2931cc86db40061b830d15f801d1249c4d3c8
ARG XDEBUGCTL_SHA256_ARM64=48543fb8aaae273c161efa05e07259cd49072a3ba0ad06669baa71b3f7f3ff32
# DDEV's fork of FiloSottile/mkcert
ARG MKCERT_VERSION=v1.4.7
ARG MKCERT_SHA256_AMD64=e7622de690775b4a05510b8f05ece3d60b63564996ecf2dde15c228a59e7e970
ARG MKCERT_SHA256_ARM64=74ac5daeeb0b110dc34daed5c1fd4e5e2b9ad7c372d4ac0a31cb73681743baf6
ARG COMPOSER_VERSION=2.11.4
ARG COMPOSER_SHA256=564e8ef1c09f08d3e3244b652e61379ee5153a8ea014debce0490ac9f81ec8de
RUN <<'EOF'
    arch=${TARGETARCH^^}
    # xdebugctl - Tool to control Xdebug settings at runtime
    suffix=""; if [ "${TARGETARCH}" != "amd64" ]; then suffix="-${TARGETARCH}"; fi
    sum=XDEBUGCTL_SHA256_${arch}
    fetch-verified "https://xdebug.org/files/binaries/xdebugctl${suffix}" /out/usr/local/bin/xdebugctl "${!sum}"
    sum=MKCERT_SHA256_${arch}
    fetch-verified "https://github.com/ddev/mkcert/releases/download/${MKCERT_VERSION}/mkcert-${MKCERT_VERSION}-linux-${TARGETARCH}" /out/usr/local/bin/mkcert "${!sum}"
    fetch-verified "https://getcomposer.org/download/${COMPOSER_VERSION}/composer.phar" /out/usr/local/bin/composer "${COMPOSER_SHA256}"
    chmod 755 /out/usr/local/bin/xdebugctl /out/usr/local/bin/mkcert
    chmod 777 /out/usr/local/bin/composer
EOF

FROM downloader AS tools-node
ARG N_VERSION=v12.0.0
ARG N_SHA256=237cd162702378f121786691965575098b40e11f80425c81b27c64ca662ae813
# n checks the Node.js download against the SHASUMS256.txt that nodejs.org publishes.
ARG NODE_VERSION=26.15.1
ARG GULP_CLI_VERSION=3.1.0
ARG YARN_VERSION=1.22.22
RUN <<'EOF'
    # npm needs libatomic1, which the images get as a dependency of other packages
    apt-get -qq update
    apt-get -qq install --no-install-recommends --no-install-suggests -y libatomic1
    fetch-verified "https://raw.githubusercontent.com/tj/n/${N_VERSION}/bin/n" /usr/local/bin/n "${N_SHA256}"
    chmod 755 /usr/local/bin/n
    # Install system Node.js, `--cleanup` is important, it removes downloaded files.
    N_PREFIX=/usr/local/n n install --cleanup "${NODE_VERSION}"
    PATH="${PATH}:/usr/local/n/bin" npm install --unsafe-perm=true --global "gulp-cli@${GULP_CLI_VERSION}" "yarn@${YARN_VERSION}"
    # Writable for any container user in group 0 (added in WriteBuildDockerfile), so
    # no project build has to chown it (#8600). Doing it in this stage keeps a second
    # copy of Node.js out of the image.
    chgrp -R 0 /usr/local/n
    chmod -R g+rwX,o-w /usr/local/n
    mkdir -p /out/usr/local/bin
    mv /usr/local/n /out/usr/local/n
    mv /usr/local/bin/n /out/usr/local/bin/n
EOF

### Install older mariadb client and mariadb-dump into /usr/local/mariadb-old/bin
### to solve variety of problems with newer mariadb-dump.
FROM downloader AS mariadb-old
ARG TARGETARCH
ARG MARIADB_OLD_URL=https://dlm.mariadb.com
ARG MARIADB_OLD_CLIENT_AMD64=3607675/MariaDB/mariadb-10.11.6/repo/debian/pool/main/m/mariadb/mariadb-client_10.11.6+maria~deb12_amd64.deb
ARG MARIADB_OLD_CLIENT_SHA256_AMD64=ae04841d863b728fc747c10d9cb57563a475cfefa26c0b7cc71fae38d715a85f
ARG MARIADB_OLD_CORE_AMD64=3607123/MariaDB/mariadb-10.11.6/repo/debian/pool/main/m/mariadb/mariadb-client-core_10.11.6+maria~deb12_amd64.deb
ARG MARIADB_OLD_CORE_SHA256_AMD64=5c013a21c0f76ad836f9cc130ccda65de6ff676b768be5aea4bc3466cdc1fd5f
ARG MARIADB_OLD_CLIENT_ARM64=3607865/MariaDB/mariadb-10.11.6/repo/debian/pool/main/m/mariadb/mariadb-client_10.11.6+maria~deb12_arm64.deb
ARG MARIADB_OLD_CLIENT_SHA256_ARM64=c65f069abe05c93f7e8d450dfbe22055eba4ebec6b524b00493f3d652b867c2b
ARG MARIADB_OLD_CORE_ARM64=3607494/MariaDB/mariadb-10.11.6/repo/debian/pool/main/m/mariadb/mariadb-client-core_10.11.6+maria~deb12_arm64.deb
ARG MARIADB_OLD_CORE_SHA256_ARM64=bb53b45c8fd08c7fd508db59c593221f3cc78bc5a68adb37481267c607b59467
RUN <<'EOF'
    arch=${TARGETARCH^^}
    cd /tmp
    for part in CLIENT CORE; do
        path=MARIADB_OLD_${part}_${arch}
        sum=MARIADB_OLD_${part}_SHA256_${arch}
        fetch-verified "${MARIADB_OLD_URL}/${!path}" "/tmp/${part}.deb" "${!sum}"
        dpkg-deb -x "/tmp/${part}.deb" extracted
    done
    mkdir -p /out/usr/local/mariadb-old/bin
    cp -ap /tmp/extracted/usr/bin/{mariadb,mariadb-dump,mysql,mysqldump} /out/usr/local/mariadb-old/bin
EOF

### Tools that only ddev-webserver ships, not the hardened image
FROM downloader AS tools-dev
ARG TARGETARCH
ARG MAILPIT_VERSION=v1.35.1
ARG MAILPIT_SHA256_AMD64=f4c0d62fcb32faa9747037990dc7667a255224055c9ed482511448fd85e94e20
ARG MAILPIT_SHA256_ARM64=50d1fbf5d9bb63c0eb283ec6061ae3bbe22ad37ec18115687303355514730874
ARG PHIVE_VERSION=0.16.0
ARG PHIVE_SHA256=1525f25afec4bcdc0aa8db7bb4b0063851332e916698daf90c747461642a42ed
ARG TERMINUS_VERSION=4.3.5
ARG TERMINUS_SHA256=b5653c9e08329ab087d4b772a98e7a733e9a5b28f9101096d860e25fba91c8d2
ARG LAGOON_CLI_VERSION=v0.33.0
ARG LAGOON_CLI_SHA256_AMD64=d8500f65d6c6c73b061cb330cef9f41c08457caf82c927735b93cfe35cf56580
ARG LAGOON_CLI_SHA256_ARM64=6b43a575ec98a79c487cb09227fcff0f373e25d5f138795ce125851a98240ead
ARG LAGOON_SYNC_VERSION=v0.10.0
ARG LAGOON_SYNC_SHA256_AMD64=e15225a2b2a3590b90d0609aead937d225199f69f48b910fc26319b68003a4ec
ARG LAGOON_SYNC_SHA256_ARM64=5f79012ae904957fc65915c9f2e61a9c1626c8ec25a328c044401f2a0b3d488e
ARG ACLI_VERSION=4.4.0
ARG ACLI_SHA256=86af4d5a31b7bd8250ae1a028c8d99729a2219d434102d9b1dfc552ece5d4f63
ARG XHPROF_VERSION=2.3.10
ARG XHPROF_SHA256=251aee99c2726ebc6126e1ff0bb2db6e2d5fd22056aa335e84db9f1055d59d95
# https://github.com/perftools/php-profiler for XHGui
ARG PHP_PROFILER_VERSION=1.4.2
ARG PHP_PROFILER_SHA256=8e527755441097094b1ad0c3be8034f157aed67939c2dc51bc3cc40447a38ede
RUN <<'EOF'
    arch=${TARGETARCH^^}
    bin=/out/usr/local/bin
    mkdir -p "${bin}"

    sum=MAILPIT_SHA256_${arch}
    fetch-verified "https://github.com/axllent/mailpit/releases/download/${MAILPIT_VERSION}/mailpit-linux-${TARGETARCH}.tar.gz" /tmp/mailpit.tar.gz "${!sum}"
    tar -zx -C "${bin}" -f /tmp/mailpit.tar.gz mailpit

    fetch-verified "https://github.com/phar-io/phive/releases/download/${PHIVE_VERSION}/phive-${PHIVE_VERSION}.phar" "${bin}/phive" "${PHIVE_SHA256}"
    fetch-verified "https://github.com/pantheon-systems/terminus/releases/download/${TERMINUS_VERSION}/terminus.phar" "${bin}/terminus" "${TERMINUS_SHA256}"
    sum=LAGOON_CLI_SHA256_${arch}
    fetch-verified "https://github.com/uselagoon/lagoon-cli/releases/download/${LAGOON_CLI_VERSION}/lagoon-cli-${LAGOON_CLI_VERSION}-linux-${TARGETARCH}" "${bin}/lagoon" "${!sum}"
    sum=LAGOON_SYNC_SHA256_${arch}
    fetch-verified "https://github.com/uselagoon/lagoon-sync/releases/download/${LAGOON_SYNC_VERSION}/lagoon-sync_${LAGOON_SYNC_VERSION:1}_linux_${TARGETARCH}" "${bin}/lagoon-sync" "${!sum}"
    fetch-verified "https://github.com/acquia/cli/releases/download/${ACLI_VERSION}/acli.phar" "${bin}/acli" "${ACLI_SHA256}"
    chmod 755 "${bin}"/{phive,terminus,lagoon,lagoon-sync,acli}

    fetch-verified "https://pecl.php.net/get/xhprof-${XHPROF_VERSION}.tgz" /tmp/xhprof.tgz "${XHPROF_SHA256}"
    mkdir -p /out/var/xhprof
    tar -zxf /tmp/xhprof.tgz --strip-components=1 -C /out/var/xhprof
    chmod ugo+rwX /out/var/xhprof/xhprof_html

    fetch-verified "https://github.com/perftools/php-profiler/archive/refs/tags/${PHP_PROFILER_VERSION}.tar.gz" /tmp/php-profiler.tar.gz "${PHP_PROFILER_SHA256}"
    mkdir -p /out/usr/local/xhgui.collector/php-profiler
    tar -zxf /tmp/php-profiler.tar.gz --no-same-owner --strip-components=1 -C /out/usr/local/xhgui.collector/php-profiler
EOF
### ------------------------END download stages-----------------------------------

### --------------------------ddev-keep-root-build--------------------------------
### Lets a process keep running as root; see ddev-keep-root.c. A separate stage
### keeps gcc out of the shipped images.
FROM base AS ddev-keep-root-build
RUN apt-get -qq update && \
    apt-get -qq install --no-install-recommends --no-install-suggests -y gcc libc6-dev && \
    gcc -shared -fPIC -O2 -Wall -o /ddev-keep-root.so /usr/local/src/ddev/ddev-keep-root.c -ldl
### ------------------------END ddev-keep-root-build------------------------------

### ------------------------ddev-php-extension-build------------------------------
### Uncomment the lines below to enable custom PHP extension builds:
#FROM base AS ddev-php-extension-build
### Use this section to add PHP extensions that need to be built manually.
### Example: The following line installs Xdebug version 3.2.2 for PHP 8.1:
#RUN /usr/local/bin/build_php_extension.sh "php8.1" "xdebug" "3.2.2" "/usr/lib/php/20210902/xdebug.so"
### See more examples in the /usr/local/bin/build_php_extension.sh script
### -----------------------END ddev-php-extension-build---------------------------

### ---------------------------ddev-php-base--------------------------------------
### The OS packages, tools, and PHP versions
FROM base AS ddev-php-base
ARG PHP_DEFAULT_VERSION
ARG PHP_VERSIONS="php8.2 php8.3 php8.4 php8.5 php8.6"
# TARGETARCH is the target architecture (e.g. arm64, amd64)
ARG TARGETARCH
ENV PATH=$PATH:/usr/local/n/bin
# composer normally screams about running as root, we don't need that.
ENV COMPOSER_ALLOW_SUPERUSER=1
ENV COMPOSER_PROCESS_TIMEOUT=2000

COPY --from=tools-yq /out/ /
# Does nothing unless DDEV_KEEP_ROOT is set. WriteBuildDockerfile deletes it from
# project images that don't need it.
COPY --from=ddev-keep-root-build /ddev-keep-root.so /usr/local/lib/ddev/ddev-keep-root.so

# Keep systemd's and php-fpm's postinst from resetting /var/log and /run/php
RUN <<'EOF'
    mkdir -p /etc/tmpfiles.d
    ln -s /dev/null /etc/tmpfiles.d/var.conf
    for v in $(yq '... comments="" | keys | .[]' /etc/php-packages.yaml); do
        ln -s /dev/null "/etc/tmpfiles.d/${v:0:4}.${v:4}-fpm.conf"
    done
    apt-get -qq update
    apt-get -qq install --no-install-recommends --no-install-suggests -y \
        apache2 \
        file \
        ghostscript \
        imagemagick \
        graphicsmagick \
        jq \
        msmtp \
        nginx \
        sqlite3
    rm -f /var/www/html/index.html /var/www/html/index.nginx-debian.html
    apt-get -qq clean
    rm -rf /var/lib/apt/lists/*
EOF

# The largest layer. Keep anything that changes more often than PHP below it.
RUN <<'EOF'
    for v in ${PHP_VERSIONS}; do
        /usr/local/bin/install_php_extensions.sh "$v" "${TARGETARCH}"
    done
    update-alternatives --set php /usr/bin/php${PHP_DEFAULT_VERSION}
    mkdir -p /etc/nginx/sites-enabled /var/lib/apache2/module/enabled_by_admin /var/lib/apache2/module/disabled_by_admin
    touch /var/log/php-fpm.log /var/log/supervisord.log /var/log/nginx/access.log /var/log/nginx/error.log
    chmod ugo+rw /var/log/php-fpm.log /var/log/supervisord.log
    chmod -R ugo+rwX /var/log/apache2 /var/log/nginx
    chmod ugo+rx /usr/local/bin/*
    ln -sf /usr/sbin/php-fpm${PHP_DEFAULT_VERSION} /usr/sbin/php-fpm
    phpdismod xhprof xdebug
    apt-get -qq autoremove -y
    apt-get -qq clean
    rm -rf /var/lib/apt/lists/* /tmp/*
EOF

### ------------------------ddev-php-extension-build------------------------------
### Remove any existing PHP extensions that will be replaced by custom-built versions:
#RUN apt-get -qq remove -y php8.1-xdebug
### After building the custom extensions, copy them from the multi-stage build:
### Note: The dates in /usr/lib/php/YYYYMMDD/ represent PHP API versions.
### For more info, see: https://unix.stackexchange.com/a/591771
#COPY --from=ddev-php-extension-build /usr/lib/php/20210902/xdebug.so /usr/lib/php/20210902/xdebug.so
### See more examples in the /usr/local/bin/build_php_extension.sh script
### -----------------------END ddev-php-extension-build---------------------------

COPY --from=tools-base /out/ /
COPY --from=tools-node /out/ /
COPY ddev-php-files /

# Writable for the per-project user, a group-0 member, so nothing is chowned
# per project; owned by www-data for the image run as uid 33 without group 0.
# Statoverrides stop ca-certificates and nginx-common resetting their dirs on upgrade.
RUN <<'EOF'
    mkdir -p /run/php /var/run/nginx /var/run/supervisor /var/run/apache2 /var/lock/apache2
    chown www-data:root /run/php /var/run/nginx /var/run/supervisor /var/run/apache2 /var/lock/apache2 /etc/alternatives /var/lib/dpkg/alternatives /usr/local/bin/composer
    chmod 775 /var/log /run/php /var/run/nginx /var/run/supervisor /var/run/apache2 /var/lock/apache2 /etc/alternatives /var/lib/dpkg/alternatives /usr/local/bin/composer
    chmod 777 /var/lib/php/sessions /etc/ssl/certs
    dpkg-statoverride --update --add root root 777 /usr/local/share/ca-certificates
    dpkg-statoverride --update --add root adm 777 /var/log/nginx
    ln -sf /run/php/php-fpm.sock /run/php-fpm.sock
EOF
### -------------------------END ddev-php-base------------------------------------

### ---------------------------ddev-webserver-base--------------------------------
### Everything ddev-webserver and ddev-webserver-prod share
FROM ddev-php-base AS ddev-webserver-base
ARG PHP_DEFAULT_VERSION
ENV DEBIAN_FRONTEND=noninteractive
ENV NGINX_SITE_TEMPLATE=/etc/nginx/nginx-site.conf
ENV APACHE_SITE_TEMPLATE=/etc/apache2/apache-site.conf
ENV TERMINUS_CACHE_DIR=/mnt/ddev-project-cache/terminus/cache
ENV CAROOT=/usr/local/lib/ddev/mkcert

WORKDIR /
COPY ddev-webserver-etc-skel /

# MariaDB apt repository: the key is from https://mariadb.com/docs/server/server-management/install-and-upgrade-mariadb/installing-mariadb/binary-packages/gpg#mariadb-community-server-debian-ubuntu-key
# Search for CHANGE_MARIADB_CLIENT to update related code.
RUN <<'EOF'
    /sbin/mkhomedir_helper www-data

    KEYRING_URL="https://supplychain.mariadb.com/mariadb-keyring-2025.gpg"
    SCRIPT=$(curl -fsSL https://r.mariadb.com/downloads/mariadb_repo_setup)
    echo "${SCRIPT}" | grep -q "${KEYRING_URL}" || (echo "ERROR: KEYRING_URL does not match mariadb_repo_setup script" >&2 && exit 1)
    KEYRING_FILE="${KEYRING_URL##*/}"
    KEYRING_PATH="/usr/share/keyrings/${KEYRING_FILE}"
    cd /tmp
    curl -fsSL -O "${KEYRING_URL}"
    curl -fsSL -O "${KEYRING_URL}.sha256"
    sha256sum -c --quiet "${KEYRING_FILE}.sha256"
    gpg --dearmor < "${KEYRING_FILE}" > "${KEYRING_PATH}"
    rm -f "${KEYRING_FILE}" "${KEYRING_FILE}.sha256"
    printf "Package: *\nPin: origin archive.mariadb.org\nPin-Priority: 1000\n" > /etc/apt/preferences.d/mariadb-archive.pref
    printf "Types: deb\nURIs: https://archive.mariadb.org/mariadb-11.8/repo/debian\nSuites: trixie\nComponents: main\nSigned-By: ${KEYRING_PATH}\n" > /etc/apt/sources.list.d/mariadb-archive.sources

    # PostgreSQL apt repository
    install -d /usr/share/postgresql-common/pgdg
    curl -s -o /usr/share/postgresql-common/pgdg/apt.postgresql.org.asc --fail https://www.postgresql.org/media/keys/ACCC4CF8.asc
    apt-get -qq update
    apt-get -qq install -y -o Dpkg::Options::="--force-confold" --no-install-recommends --no-install-suggests postgresql-common
    /usr/share/postgresql-common/pgdg/apt.postgresql.org.sh -y

    apt-get -qq update
    apt-get -qq install -y -o Dpkg::Options::="--force-confold" --no-install-recommends --no-install-suggests \
        bash-completion \
        cron \
        gettext \
        gpgv \
        graphviz \
        less \
        libcap2-bin \
        `# AVIF write support for ImageMagick` \
        libheif-plugin-aomdec \
        libheif-plugin-aomenc \
        `# HEIC write support for ImageMagick` \
        libheif-plugin-libde265 \
        libheif-plugin-x265 \
        libldap-common \
        `# SVG support for ImageMagick` \
        libmagickcore-7.q16-10-extra \
        locales \
        mariadb-client \
        openssh-client \
        patch \
        postgresql-client \
        pv \
        python-is-python3 \
        `# For QR codes in ddev share` \
        qrencode \
        rsync \
        supervisor \
        unzip \
        vim-tiny \
        xz-utils \
        zip
    update-alternatives --install /usr/bin/vim vim /usr/bin/vim.tiny 10
    # Configure APT to use gpgv for signature verification to avoid SHA1 deprecation issues
    echo 'APT::Key::gpgvcommand "/usr/bin/gpgv";' > /etc/apt/apt.conf.d/99-use-gpgv
    # Arbitrary user needs to be able to bind to privileged ports (for nginx and apache2)
    setcap CAP_NET_BIND_SERVICE=+eip /usr/sbin/nginx
    setcap CAP_NET_BIND_SERVICE=+eip /usr/sbin/apache2

    # Blackfire apt repository, and the PHP probe both images ship.
    # Blackfire outputs errors about not having systemd, but they do no harm to our usage
    curl -s --fail https://packages.blackfire.io/gpg.key > /usr/share/keyrings/blackfire-archive-keyring.asc
    printf "Types: deb\nURIs: http://packages.blackfire.io/debian/\nSuites: any\nComponents: main\nSigned-By: /usr/share/keyrings/blackfire-archive-keyring.asc\n" > /etc/apt/sources.list.d/blackfire.sources
    apt-get -qq update
    apt-get -qq install -o Dpkg::Options::="--force-confold" --no-install-recommends --no-install-suggests -y blackfire-php 2>/dev/null
    phpdismod blackfire xhprof

    apt-get -qq autoremove
    apt-get -qq clean -y
    rm -rf /var/lib/apt/lists/* /tmp/*
EOF

COPY --from=mariadb-old /out/ /
COPY ddev-webserver-base-files /

RUN <<'EOF'
    # Compatibility for user and add-on supervisor configs that still log to the old FIFO
    ln -sf /proc/1/fd/1 /var/tmp/logpipe
    sed -i 's#listen = /run/php-fpm.sock#listen = /run/php/php-fpm.sock#' /etc/php/*/fpm/pool.d/www.conf

    # Debian's nginx sends backends $host, without the port, which breaks URLs on a
    # nonstandard router port (#8555, Debian bug #1126960). Send $http_host instead,
    # and correct Debian's comments that say not to.
    sed -i 's#^\(\w\+_param\s\+HTTP_HOST\s\+\)$host;#\1$http_host;#' /etc/nginx/fastcgi_params /etc/nginx/scgi_params /etc/nginx/uwsgi_params
    sed -i 's#^\(proxy_set_header\s\+Host\s\+\)$host;#\1$http_host;#' /etc/nginx/proxy_params
    sed -i 's@^# Do not use HTTP_HOST as "$http_host"\.@# DDEV: the HTTP_HOST line below intentionally uses $http_host to preserve a nonstandard router port (ddev/ddev#8555); Debian set $host as a workaround for bug #1126960, which strips the port.@' /etc/nginx/fastcgi_params /etc/nginx/scgi_params /etc/nginx/uwsgi_params
    sed -i 's@^# Do not set the `Host` header as "$http_host"\.@# DDEV: the Host line below intentionally uses $http_host to preserve a nonstandard router port (ddev/ddev#8555); Debian set $host as a workaround for bug #1126960, which strips the port.@' /etc/nginx/proxy_params
    # Fail the build when Debian changes these lines: either the seds need fixing, or
    # nginx 1.30.0+ keeps the port itself and this workaround can go.
    for f in /etc/nginx/fastcgi_params /etc/nginx/scgi_params /etc/nginx/uwsgi_params; do
      if ! grep -Eq '^[a-z]+_param[[:space:]]+HTTP_HOST[[:space:]]+\$http_host;' "$f"; then
        echo "ERROR: ${f}: HTTP_HOST is not set to \$http_host after the rewrite." >&2
        echo "Debian's nginx-common line changed (bug #1126960 / ddev/ddev#8555)." >&2
        echo "If upstream now preserves the port (nginx 1.30.0 \$host\$is_request_port\$request_port), remove this workaround; otherwise fix the seds above." >&2
        exit 1
      fi
    done
    if ! grep -Eq '^proxy_set_header[[:space:]]+Host[[:space:]]+\$http_host;' /etc/nginx/proxy_params; then
      echo "ERROR: /etc/nginx/proxy_params: Host is not set to \$http_host after the rewrite (bug #1126960 / ddev/ddev#8555)." >&2
      exit 1
    fi

    locale-gen

    # The wrappers disable one-way TLS verification, on by default in MariaDB 11.4+.
    # Search for CHANGE_MARIADB_CLIENT to update related code.
    DDEV_DATABASE="mariadb:11.8" mariadb-compat-install.sh
    DDEV_DATABASE="mariadb:11.8" mariadb-skip-ssl-wrapper-install.sh

    # Register php-fpm as an alternative so versions can be switched at runtime
    for v in /usr/sbin/php-fpm[0-9]*; do
      ver="${v#/usr/sbin/php-fpm}"
      prio="${ver//./}"
      update-alternatives --install /usr/sbin/php-fpm php-fpm "$v" "$prio"
    done
    update-alternatives --set php-fpm /usr/sbin/php-fpm${PHP_DEFAULT_VERSION}

    # we need to create the /var/cache/nginx and /var/lib/nginx manually for the arm64 image and chmod them, please don't remove them!
    mkdir -p /mnt/ddev-global-cache ${CAROOT} /mnt/ddev-project-cache /var/cache/nginx /var/lib/nginx
    chmod -R ugo+rw /mnt/ddev-global-cache/ ${CAROOT} /mnt/ddev-project-cache/
    ln -s ${CAROOT} /mnt/ddev-global-cache/mkcert
    chmod -fR ugo+w /etc/nginx /var/cache/nginx /var/lib/nginx /var/www /etc/php/*/*/conf.d/ /var/lib/php/modules /etc/php /etc/apache2 /var/lib/apache2 /mnt/ddev-global-cache/*

    a2dismod mpm_event
    a2enmod ssl headers expires
    update-alternatives --set php /usr/bin/php${PHP_DEFAULT_VERSION}
    rm -rf /var/lib/apt/lists/* /tmp/*
EOF

ENV PHP_DEFAULT_VERSION=${PHP_DEFAULT_VERSION}
ENV TERMINUS_HIDE_UPDATE_MESSAGE=1
ENV COMPOSER_CACHE_DIR=/mnt/ddev-project-cache/composer
ENV LANG=C.UTF-8
ENV TERM=xterm
ENV BASH_ENV=/etc/bash.nointeractive.bashrc
ENV PLATFORMSH_CLI_UPDATES_CHECK=0
HEALTHCHECK --interval=1s --retries=120 --timeout=120s --start-period=120s CMD ["/healthcheck.sh"]
CMD ["/start.sh"]
### -------------------------END ddev-webserver-base------------------------------

### ---------------------------ddev-webserver-prod--------------------------------
### The hardened image: ddev-webserver-base without the development tools
FROM ddev-webserver-base AS ddev-webserver-prod
COPY ddev-webserver-prod-files /
COPY ddev-webserver-base-scripts /
COPY ddev-webserver-prod-scripts /
RUN chmod -R ugo+rw /home && \
    chmod ugo+x /start.sh /healthcheck.sh && \
    /sbin/mkhomedir_helper www-data
# Restore Docker's default shell for RUN lines in project and add-on Dockerfiles
SHELL ["/bin/sh", "-c"]
### -------------------------END ddev-webserver-prod------------------------------

### -----------------------------ddev-webserver-----------------------------------
### The regular image: ddev-webserver-base plus the development tools
FROM ddev-webserver-base AS ddev-webserver
ENV MH_SMTP_BIND_ADDR=127.0.0.1:1025
ENV XHPROF_OUTPUT_DIR=/tmp/xhprof

# Upsun's apt repository is set up as in https://raw.githubusercontent.com/platformsh/cli/main/installer.sh
RUN <<'EOF'
    mkdir -p /etc/apt/keyrings
    curl -fsSL https://repositories.upsun.com/gpg.key -o /etc/apt/keyrings/upsun.asc
    printf "Types: deb\nURIs: https://repositories.upsun.com/debian/\nSuites: stable\nComponents: main\nSigned-By: /etc/apt/keyrings/upsun.asc\n" > /etc/apt/sources.list.d/upsun.sources
    apt-get -qq update
    apt-get -qq install -o Dpkg::Options::="--force-confold" --no-install-recommends --no-install-suggests -y \
        blackfire \
        fontconfig \
        iproute2 \
        iputils-ping \
        libpcre3 \
        nano \
        ncurses-bin \
        netcat-traditional \
        sudo \
        telnet \
        tree
    apt-get -qq install -y platformsh-cli upsun-cli

    # ping needs more privileges on lima-rootless
    setcap cap_net_raw+p /usr/bin/ping
    # The blackfire package sets /dev/null as its user's home, which breaks some setups
    mkdir -p /home/blackfire
    chown blackfire:blackfire /home/blackfire
    usermod -d /home/blackfire blackfire
    mkdir -p /opt/phpstorm-coverage /run/blackfire
    chmod a+rw /opt/phpstorm-coverage
    chown www-data:root /run/blackfire
    chmod 775 /run/blackfire

    apt-get -qq clean -y
    rm -rf /var/lib/apt/lists/* /tmp/*
EOF

COPY --from=tools-dev /out/ /
COPY ddev-webserver-dev-base-files /
# DDEV's scripts change most often, so each image copies them after its packages
COPY ddev-webserver-base-scripts /
RUN chmod ugo+rx /usr/local/bin/* && \
    chmod -R ugo+rw /usr/local/xhgui.collector
SHELL ["/bin/sh", "-c"]
### ----------------------------END ddev-webserver--------------------------------
# ddev-release-marker: v1.25.6
