#!/usr/bin/env bash
set -x
set -eu
set -o pipefail

export DATADIR=/var/lib/mysql

SOCKET=/var/tmp/mysql.sock
DEFAULTS_FILE=/tmp/my.cnf
rm -f /tmp/healthy

# GitHub Actions' AppArmor blocks mysqld from reading /etc/my.cnf, so it
# silently runs with zero config instead of erroring; create_base_db.sh
# works around the same thing at build time. /tmp not /var/tmp: mysqld
# refuses a world-writable config, and a rootless UID can't replace the
# root-owned copy already baked into /var/tmp.
cp -f /etc/my.cnf $DEFAULTS_FILE

# Fallback only - once --defaults-file loads, mysqld shouldn't need
# /run/mysqld at all. chmod fails harmlessly if the dir already exists
# and this process isn't its owner (only owner/root can chmod a path).
mkdir -p /run/mysqld
chmod ugo+rwx /run/mysqld 2>/dev/null || true

# We can't just switch on database type here, because early versions
# of mariadb used xtrabackup
export BACKUPTOOL=mariabackup
export STREAMTOOL=mbstream
# mariabackup was renamed mariadb-backup; older MariaDB (<10.4) only has the old name.
if command -v mariadb-backup >/dev/null 2>&1 ; then
  BACKUPTOOL="mariadb-backup"
fi
if command -v xtrabackup >/dev/null 2>&1 ; then
  BACKUPTOOL="xtrabackup"
  STREAMTOOL="xbstream"
fi


# Wait for mysql server to be ready.
function serverwait {
	for i in {60..0};
	do
        if mysqladmin ping -uroot --socket=$SOCKET >/dev/null 2>&1; then
            return 0
        fi
        # Test to make sure we got it started in the first place. kill -s 0 just tests to see if process exists.
        if ! kill -s 0 $pid 2>/dev/null; then
            echo "MariaDB initialization startup failed"
            return 2
        fi
        sleep 1
	done
	return 1
}

# There may be a snapshots volume mounted on /mnt/snapshots
# But if not, it means we can use snapshots from /mnt/ddev_config/snapshots
if [ ! -d /mnt/snapshots ]; then
  ln -sf /mnt/ddev_config/ddev_snapshots /mnt/snapshots
fi
# The restore_snapshot arg stays with the container, so a plain `docker restart`
# passes it again. This marker keeps that from overwriting newer data. DDEV
# creates a new container, without the marker, for each restore.
RESTORED_MARKER=/var/tmp/.snapshot_restored

# Set to the directory a snapshot or seed is extracted to, for later removal.
# Stays empty for a snapshot directory, which belongs to the user.
extracted_dir=""

# If we have a restore_snapshot arg, get the snapshot file/directory
# otherwise, fail and abort startup
if [ $# = "2" ] && [ "${1:-}" = "restore_snapshot" ] && [ ! -f "${RESTORED_MARKER}" ] ; then
  snapshot_basename=${2:-nothingthere}
  # An absolute path lets ddev point at a snapshot mounted somewhere other than
  # /mnt/snapshots, as `ddev start --seed-snapshot` does with a file outside the
  # project.
  case "${snapshot_basename}" in
    /*) snapshot="${snapshot_basename}" ;;
    *)  snapshot="/mnt/snapshots/${snapshot_basename}" ;;
  esac
  snapshot_basename=$(basename "${snapshot_basename}")
  # If a compressed snapshot file is passed in, decompress and extract stream
  if [ -f "$snapshot" ]; then
    echo "Restoring from snapshot file $snapshot"
    ext="${snapshot_basename##*.}"
    target="/var/tmp/${snapshot_basename}"
    extracted_dir="${target}"
    # An interrupted extraction leaves files that the stream tool won't overwrite
    rm -rf "${target}"
    mkdir -p "${target}"
    cd "${target}"
    case "$ext" in
      zst)
        # Only use zstdmt if multithreading is supported (zstd 1.2.0+).
        "$(command -v zstdmt 2>/dev/null || echo zstd)" -dc --quiet "${snapshot}" | ${STREAMTOOL} -x
        ;;
      gz)
        gunzip -c "${snapshot}" | ${STREAMTOOL} -x
        ;;
      mbstream|xbstream)
        # Uncompressed raw backup-tool stream, no decompressor needed.
        ${STREAMTOOL} -x < "${snapshot}"
        ;;
      *)
        echo "Unknown snapshot compression: .$ext"
        exit 101
        ;;
    esac
    rm -rf ${DATADIR}/*
  # Otherwise use it as is from the directory
  elif [ -d "$snapshot" ] ; then
    echo "Restoring from snapshot directory $snapshot"
    target="${snapshot}"
    # Ugly macOS .DS_Store in this directory can break the restore
    find ${snapshot} -name .DS_Store -print0 | xargs rm -f
    rm -rf ${DATADIR}/*
  else
    echo "$snapshot does not exist, not attempting restore of snapshot"
    unset snapshot
    exit 101
  fi
fi

PATH=$PATH:/usr/sbin:/usr/local/bin:/usr/local/mysql/bin mysqld -V 2>/dev/null  | awk '{print $3}' > /tmp/raw_mysql_version.txt
# mysqld -V gives us the version in the form of 5.7.28-log for mysql or
# 5.5.64-MariaDB-1~trusty for MariaDB. Detect database type and version and output
# mysql-8.0 or mariadb-10.5.
server_db_version=$(awk -F- '{ sub( /\.[0-9]+(-.*)?$/, "", $1); server_type="mysql"; if ($2 ~ /^MariaDB/) { server_type="mariadb" }; print server_type "_" $1 }' /tmp/raw_mysql_version.txt)
rm -f /tmp/raw_mysql_version.txt

# If we have extra cnf files from user, copy them to where they go.
if [ -d /mnt/ddev_config/mysql ] && [ "$(echo /mnt/ddev_config/mysql/*.cnf)" != "/mnt/ddev_config/mysql/*.cnf" ] ; then
  # Ensure re-copying of custom files works on restart.
  # Has to ignore errors that arise if no custom files have been copied yet.
  chmod -f -R u+w /etc/mysql/conf.d/* || true
  cp /mnt/ddev_config/mysql/*.cnf /etc/mysql/conf.d
  # Ignore errors on files such as .gitmanaged
  chmod -f -R ugo-w /etc/mysql/conf.d/*
fi

# Symlink version-specific configuration if there is any
# For example, mysql_8.cnf.txt would be linked for mysql_8.0 and mysql_8.4
# Or mysql_5.cnf.txt would be linked for mysql 5.5/6/7
# Or mariadb.cnf.txt would be linked for any mariadb if there were not a more specific file

CONFIG_DIR="/etc/mysql/version-conf.d"

# Extract database type and version
DB_TYPE="${server_db_version%%_*}"  # Everything before the first "_"
DB_VERSION="${server_db_version#*_}"  # Everything after the first "_"
DB_MAJOR_VERSION="${DB_VERSION%%.*}"  # Major version (first part before ".")
DB_BASE="${DB_TYPE}_${DB_MAJOR_VERSION}"  # e.g., "mysql_8" or "mariadb_5"

# Initialize symlinks
echo "Initializing version-specific configuration for ${server_db_version}..."
mkdir -p "${CONFIG_DIR}"

# Find the best match configuration file
BEST_MATCH=""
if [ -f "${CONFIG_DIR}/${server_db_version}.cnf.txt" ]; then
    # Exact match for the full version
    BEST_MATCH="${CONFIG_DIR}/${server_db_version}.cnf.txt"
elif [ -f "${CONFIG_DIR}/${DB_BASE}.cnf.txt" ]; then
    # Fallback to major version match
    BEST_MATCH="${CONFIG_DIR}/${DB_BASE}.cnf.txt"
elif [ -f "${CONFIG_DIR}/${DB_TYPE}.cnf.txt" ]; then
    # Fallback to generic type match
    BEST_MATCH="${CONFIG_DIR}/${DB_TYPE}.cnf.txt"
fi

# Link the best match configuration
if [ -n "${BEST_MATCH}" ]; then
    # MySQL 5.5 !includedir skips names with more than one dot, like mysql_5.5.cnf
    LINK_NAME="$(basename "${BEST_MATCH}" .cnf.txt)"
    LINK_NAME="${CONFIG_DIR}/${LINK_NAME//./_}.cnf"
    ln -sf "${BEST_MATCH}" "${LINK_NAME}"
    echo "Linked ${BEST_MATCH} -> ${LINK_NAME}"
else
    echo "No matching special configuration found for $server_db_version. Skipping."
fi
# chmod -f ugo-w /etc/mysql/version-conf.d/*.cnf


# If mariadb has not been initialized, copy in the base image from a base_db
# seed or from a provided $snapshot_dir. The base_db seed is looked up in
# priority order:
#   1. /mysqlbase/custom/base_db.*  - baked into a derived image
#   2. /mysqlbase/base_db.*         - the stock DDEV starter database
# At each location, a .zst seed is preferred over .gz; .gz only exists at all
# for db versions (e.g. MariaDB 5.5) whose base image lacks zstd. .mbstream/
# .xbstream are uncompressed raw backup-tool streams, checked last so an
# existing compressed seed still wins if one happens to also be present.

# A project-level seed snapshot doesn't appear here: ddev hands it over as a
# restore_snapshot argument, which works the same way on an empty datadir.
if [ ! -f "${DATADIR}/db_mariadb_version.txt" ]; then
    # If snapshot_dir is not set, this is a normal startup, so
    # tell healthcheck to wait by touching /tmp/initializing
    if [ -z "${snapshot:-}" ] ; then
      touch /tmp/initializing
    fi
    if [ "${target:-}" = "" ]; then
      target=/var/tmp/base_db
      extracted_dir="${target}"
      rm -rf "${target}"
      mkdir -p ${target} && cd ${target}

      snapshot=""
      for candidate in \
        "/mysqlbase/custom/base_db.zst" \
        "/mysqlbase/custom/base_db.gz" \
        "/mysqlbase/custom/base_db.mbstream" \
        "/mysqlbase/custom/base_db.xbstream" \
        "/mysqlbase/base_db.zst" \
        "/mysqlbase/base_db.gz" \
        "/mysqlbase/base_db.mbstream" \
        "/mysqlbase/base_db.xbstream" \
      ; do
        if [ -f "${candidate}" ]; then
          snapshot="${candidate}"
          break
        fi
      done
      if [ -z "${snapshot}" ]; then
        echo "No base_db seed found in /mysqlbase/custom or /mysqlbase"
        exit 102
      fi
      case "${snapshot}" in
        *.zst)
          # Only use zstdmt if multithreading is supported (zstd 1.2.0+).
          "$(command -v zstdmt 2>/dev/null || echo zstd)" -dc --quiet "${snapshot}" | ${STREAMTOOL} -x
          ;;
        *.gz)
          gunzip -c "${snapshot}" | ${STREAMTOOL} -x
          ;;
        *.mbstream|*.xbstream)
          # Uncompressed raw backup-tool stream, no decompressor needed.
          ${STREAMTOOL} -x < "${snapshot}"
          ;;
      esac
    fi
    name=$(basename $target)

    rm -rf ${DATADIR}/* ${DATADIR}/.[a-z]*
    ${BACKUPTOOL} --datadir=${DATADIR} --prepare --skip-innodb-use-native-aio --target-dir "$target" --user=root --password=root 2>&1 | tee "/var/log/mariabackup_prepare_$name.log"
    ${BACKUPTOOL} --datadir=${DATADIR} --copy-back --skip-innodb-use-native-aio --force-non-empty-directories --target-dir "$target" --user=root --password=root 2>&1 | tee "/var/log/mariabackup_copy_back_$name.log"
    echo ${server_db_version} >${DATADIR}/db_mariadb_version.txt
    echo "Database initialized from ${target}"
    if [ "${1:-}" = "restore_snapshot" ]; then
      touch "${RESTORED_MARKER}"
    fi
    if [ -n "${extracted_dir}" ]; then
      # Leave the directory first, so mysqld doesn't start in a deleted one
      cd /
      rm -rf "${extracted_dir}"
    fi
    rm -f /tmp/initializing
fi

# db_mariadb_version.txt may be "mariadb_10.5" or "mysql_8.0" or old "10.0" or "8.0"
database_db_version=$(cat ${DATADIR}/db_mariadb_version.txt)
# If we have an old-style reference, like "10.5", prefix it with the database type
if [ "${database_db_version#*_}" = "${database_db_version}" ]; then
  database_db_version="${server_db_version%_*}_${database_db_version}"
fi

if [ "${server_db_version}" != "${database_db_version}" ]; then
   echo "Starting with db server version=${server_db_version} but database was created with '${database_db_version}'."
   echo "Attempting upgrade, but it may not work, you may need to export your database, 'ddev delete --omit-snapshot', start, and reimport".

    PATH=$PATH:/usr/sbin:/usr/local/bin:/usr/local/mysql/bin mysqld --defaults-file=$DEFAULTS_FILE --skip-networking --skip-grant-tables --socket=$SOCKET >/tmp/mysqld_temp_startup.log 2>&1 &
    pid=$!
    set +x
    if ! serverwait ; then
        echo "Failed to get mysqld running to run mysql_upgrade"
        exit 103
    fi
    set -x
    echo "Attempting mysql_upgrade because db server version ${server_db_version} is not the same as database db version ${database_db_version}"
    mysql_upgrade --socket=$SOCKET
    kill $pid
fi

# And update the server db version we have here.
echo ${server_db_version} >${DATADIR:-/var/lib/mysql}/db_mariadb_version.txt

mkdir -p /mnt/ddev-global-cache/{bashhistory,mysqlhistory}/${HOSTNAME} || true

# Zero out the error and slow query logs at start
printf "" > ${DATADIR:-/var/lib/mysql}/mysqld.err
printf "" > ${DATADIR:-/var/lib/mysql}/slow.log

echo
echo 'MySQL init process done. Ready for start up.'
echo

echo "Starting mysqld."
tail -f /var/log/mysqld.log ${DATADIR:-/var/lib/mysql}/mysqld.err ${DATADIR:-/var/lib/mysql}/slow.log &
exec mysqld --defaults-file=$DEFAULTS_FILE
