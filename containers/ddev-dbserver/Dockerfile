# syntax=docker/dockerfile:1
# check=skip=SecretsUsedInArgOrEnv

ARG BASE_IMAGE="scratch"
ARG DB_PINNED_VERSION="latest"
FROM ${BASE_IMAGE}:${DB_PINNED_VERSION}
SHELL ["/bin/bash", "-eu","-o", "pipefail",  "-c"]

# This must be reiterated because everything is emptied on FROM
ARG BASE_IMAGE
ARG DB_TYPE
ARG DB_MAJOR_VERSION

ARG PERCONA_SETUP_URL=https://repo.percona.com/apt/percona-release_latest.generic_all.deb

ARG LANG=C.UTF-8
ARG MYSQL_DATABASE=db
ARG MYSQL_USER=db
ARG MYSQL_PASSWORD=db
ARG MYSQL_ROOT_PASSWORD=root

SHELL ["/bin/bash", "-c"]

# Fix APT for Debian Stretch (EOL; upstream mirrors disabled)
# Based on: https://serverfault.com/a/1131653
RUN <<EOF
    set -eu -o pipefail
    if grep "Debian GNU/Linux 9" /etc/issue >/dev/null; then
        rm -f /etc/apt/sources.list.d/mysql.list
        echo "deb http://archive.debian.org/debian/ stretch main contrib non-free" >/etc/apt/sources.list
        echo "deb http://archive.debian.org/debian-security/ stretch/updates main contrib non-free" >>/etc/apt/sources.list
        apt-get -qq update -o Acquire::AllowInsecureRepositories=true -o Acquire::AllowDowngradeToInsecureRepositories=true -o APT::Get::AllowUnauthenticated=true
        DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends --no-install-suggests -o APT::Get::AllowUnauthenticated=true debian-archive-keyring
    fi
EOF

# Older versions of mariadb have been removed from
# the mariadb apt repository, so we don't want to
# look there when doing apt-get update. And we don't use new packages from there.
# And we're going to install our own percona.list if needed, so get that if needed
# and remove it here
USER root
RUN rm -f /etc/apt/sources.list.d/mariadb.list /etc/apt/sources.list.d/percona.list
RUN <<EOF
    set -eu -o pipefail
    # Some base images (ddev/mysql:5.7, for example) ship old package lists.
    # When the mirrors can't be reached, apt-get update only warns and apt
    # then installs from those old lists, failing later on a .deb that has
    # since been removed from the mirror. Remove them, so apt can only use
    # what this update fetches.
    rm -rf /var/lib/apt/lists/*
    mkdir -p /var/lib/apt/lists/partial
    apt-get update 2>&1 | tee /tmp/apt-update.log
    # apt-get update exits 0 even when every repository failed to download.
    if grep -E '^(W: Failed to fetch|E: )' /tmp/apt-update.log >/dev/null; then
        echo "WARNING: apt-get update could not download some package lists:" >&2
        grep -E '^(W: Failed to fetch|E: )' /tmp/apt-update.log >&2
    fi
    if ! find /var/lib/apt/lists -maxdepth 1 -name '*_Packages*' | grep . >/dev/null; then
        echo "ERROR: apt-get update downloaded no package lists, so no packages can be installed." >&2
        echo "Check that this build can reach the mirrors in /etc/apt/sources.list*." >&2
        exit 1
    fi
    rm -f /tmp/apt-update.log
    # gzip, passwd, and procps are explicitly listed because the DHI (Docker
    # Hardened Image) base used for mysql 8.0/8.4 does not preinstall them, while
    # the previous (bitnami) base did: the runtime scripts use gunzip, creating
    # the www-data user below needs useradd, and procps provides `ps`.
    DEBIAN_FRONTEND=noninteractive apt-get install -y -o Dpkg::Options::="--force-confold" bzip2 curl gnupg gpgv gzip less lsb-release passwd procps pv tzdata vim-tiny wget
    update-alternatives --install /usr/bin/vim vim /usr/bin/vim.tiny 10

    # Install tzdata-legacy to avoid issues with deprecated timezones
    if apt-cache show tzdata-legacy >/dev/null 2>&1; then
        DEBIAN_FRONTEND=noninteractive apt-get install -y -o Dpkg::Options::="--force-confold" tzdata-legacy
    fi

    # The minimal DHI base provides the PAM modules but not the generated common-*
    # PAM files that the previous base had (used by su and other PAM stacks).
    # Regenerate them with pam-auth-update. No-op on bases that already have them.
    if command -v pam-auth-update >/dev/null 2>&1 && [ ! -f /etc/pam.d/common-auth ]; then
        DEBIAN_FRONTEND=noninteractive pam-auth-update --force
    fi
EOF

# Configure APT to use gpgv for signature verification to avoid SHA1 deprecation issues
RUN echo 'APT::Key::gpgvcommand "/usr/bin/gpgv";' > /etc/apt/apt.conf.d/99-use-gpgv

RUN <<EOF
    set -eu -o pipefail
    arch=$(dpkg --print-architecture)
    set -x;
    if ( ! command -v xtrabackup && ! command -v mariadb-backup && ! command -v mariabackup ); then
        curl -o /tmp/percona_release_latest.deb --fail -sSL ${PERCONA_SETUP_URL}
        apt-get install -y /tmp/percona_release_latest.deb
        rm /tmp/percona_release_latest.deb

        # Use http when connecting. This only affects MariaDB 5.5
        if [ "$(lsb_release -i -s)" = "Ubuntu" ] && "$(lsb_release -r -s)" <= "16.04" ]; then sed -i s/https:/http:/g /etc/apt/sources.list.d/percona.list; fi

        case ${DB_MAJOR_VERSION} in
            "8.0")
                percona-release setup pxb80
                pxb_pkg=percona-xtrabackup-80
                ;;

            "8.4")
                percona-release setup pxb84lts
                pxb_pkg=percona-xtrabackup-84
                ;;

            "9.7")
                # Unlike pxb80/pxb84lts/pxb24 above, "percona-release setup" does
                # not yet recognize a 9.7 alias (its alias table has no pxb97lts
                # entry, so it mis-derives the repo name). "enable" with the full
                # repo name works and matches Percona's own install docs.
                percona-release enable pxb-97-lts
                pxb_pkg=percona-xtrabackup-97
                ;;
            # Older versions of mysql and a few mariadb use pxb24
            *)
                percona-release setup pxb24
                apt-get update && apt-get install -qq -y percona-xtrabackup-24
                ;;
        esac

        # The DHI-based versions' packages have an unneeded libcurl4-openssl-dev
        # dependency, whose -dev chain must exactly match the base image's runtime
        # libs and breaks the build whenever DHI's repo drifts (#8925).
        if [ -n "${pxb_pkg:-}" ]; then
            apt-get -qq update
            mkdir /tmp/pxb && chown _apt /tmp/pxb && cd /tmp/pxb
            apt-get -qq download ${pxb_pkg}
            dpkg-deb -R ${pxb_pkg}_*.deb pxb
            sed -i -E '/^Depends:/ { s/, *libcurl4-openssl-dev[^,]*//; s/libcurl4-openssl-dev[^,]*, *// }' pxb/DEBIAN/control
            dpkg-deb -Znone -b pxb pxb.deb >/dev/null
            apt-get -qq install -y ./pxb.deb
            cd / && rm -rf /tmp/pxb
        fi
    fi
EOF

# Install zstd for database snapshots.
RUN <<EOF
    set -eu -o pipefail
    if ! grep "Ubuntu 14.04" /etc/issue >/dev/null; then
        apt-get -qq update && DEBIAN_FRONTEND=noninteractive apt-get install -y -o Dpkg::Options::="--force-confold" zstd
    fi
EOF

RUN apt-get -qq autoclean

RUN rm -rf /var/lib/mysql /etc/mysql
RUN mkdir -p /var/lib/mysql

ADD files /

ARG MYSQL_UNIX_PORT=/var/tmp/mysql.sock
RUN mkdir -p /var/log /var/tmp/mysqlbase /etc/mysql/conf.d && chmod -R ugo+wx /var/log /var/tmp/mysqlbase /etc/mysql/conf.d
RUN  ln -sf /tmp/mysqlx.sock ${MYSQL_UNIX_PORT}
RUN if ! id mysql &>/dev/null ; then useradd -u 112 mysql; fi

# Install MySQL compatibility wrappers for MariaDB 11.x+ (needed by create_base_db.sh and at runtime)
RUN /mariadb-compat-install.sh

# Build a starter base db. BASE_DB_UNCOMPRESSED=true bakes in an uncompressed
# base_db instead, for a from-source build trading image size for zero
# first-boot decompression cost - see https://github.com/ddev/ddev/issues/8665.
ARG BASE_DB_UNCOMPRESSED=false
ENV BASE_DB_UNCOMPRESSED=${BASE_DB_UNCOMPRESSED}
RUN /create_base_db.sh

RUN chmod ugo+x /healthcheck.sh

# But make sure these are right
RUN chmod ugo+wx /mnt /var/tmp

RUN rm -rf /var/lib/mysql/*
RUN chmod -R ugo+rw /var/lib/mysql /etc/mysql/conf.d /mysqlbase && find /mysqlbase -type d | xargs chmod ugo+rwx
# version-conf.d should be writable so we can symlink, but the actual config files should not be
RUN chmod ugo+w /etc/mysql/version-conf.d && chmod -R ugo-w /etc/mysql/version-conf.d/*

RUN mkdir -p /var/run/mysqld && chmod ugo+rwx /var/run/mysqld

# The DHI base used for mysql 8.0/8.4 does not include the www-data user that
# mkhomedir_helper expects, so create it if it's missing.
RUN if ! id www-data &>/dev/null; then useradd -u 33 -d /var/www www-data || useradd www-data; fi
RUN /sbin/mkhomedir_helper www-data

# Normal upstream image doesn't actually have /home/mysql created
# Make sure it's there in case user 999 (mysql) is using this image.
# (The DHI mysql base already creates it, so use mkdir -p.)
RUN mkdir -p /home/mysql && chown mysql:mysql /home/mysql

# Records the image tag this image was built as, so DDEV can tell which of its
# image generations an image belongs to even after the tag is lost - for
# example in a derived image built FROM this one and pinned via `dbimage`.
ARG DDEV_IMAGE_TAG="unknown"
LABEL com.ddev.image-tag="${DDEV_IMAGE_TAG}"

ENTRYPOINT ["/docker-entrypoint.sh"]

EXPOSE 3306
# The following line overrides any cmd entry
CMD []
HEALTHCHECK --interval=1s --retries=30 --timeout=120s CMD ["/healthcheck.sh"]
# ddev-release-marker: v1.26.0-alpha1
