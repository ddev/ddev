#!/usr/bin/env bats

setup() {
  PROJNAME=my-laravel-site
  load 'common-setup'
  _common_setup
}

# executed after each test
teardown() {
  _common_teardown
}

@test "Laravel composer based quickstart with $(ddev --version)" {
  PROJNAME=my-laravel-composer-site

  run -0 mkdir -p my-laravel-composer-site
  cd my-laravel-composer-site

  run -0 ddev config --project-type=laravel --docroot=public

  run -0 ddev start -y

  run -0 _retry ddev composer create-project laravel/laravel

  _extra_info

  DDEV_DEBUG=true run -0 ddev launch
  assert_output --partial "FULLURL ${PRIMARY_URL}"

  # validate running project
  run -0 curl -sSfI ${PRIMARY_URL}
  assert_output --partial "HTTP/2 200"

  _assert_page_contains ${PRIMARY_URL} "Laravel"

  # check used database
  run -0 ddev artisan about
  assert_output --partial "mariadb"
}

@test "Laravel composer (SQLite) based quickstart with $(ddev --version)" {
  PROJNAME=my-laravel-sqlite-site

  run -0 mkdir -p my-laravel-sqlite-site
  cd my-laravel-sqlite-site

  run -0 ddev config --project-type=laravel --docroot=public --omit-containers=db

  run -0 ddev start -y

  run -0 _retry ddev composer create-project laravel/laravel

  _extra_info

  DDEV_DEBUG=true run -0 ddev launch
  assert_output --partial "FULLURL ${PRIMARY_URL}"

  # validate running project
  run -0 curl -sSfI ${PRIMARY_URL}
  assert_output --partial "HTTP/2 200"

  _assert_page_contains ${PRIMARY_URL} "Laravel"

  # check used database
  run -0 ddev artisan about
  assert_output --partial "sqlite"
}

@test "Laravel CLI quickstart with $(ddev --version)" {
  PROJNAME=my-laravel-cli-site

  run -0 mkdir -p my-laravel-cli-site
  cd my-laravel-cli-site

  run -0 ddev config --project-type=laravel --docroot=public

  run -0 ddev start -y

  # flags shown in the quickstart
  run -0 ddev exec laravel new --help
  assert_output --partial "--php"
  assert_output --partial "--react"
  assert_output --partial "--svelte"
  assert_output --partial "--vue"
  assert_output --partial "--livewire"

  run -0 ddev exec laravel new temp --php

  run -0 ddev exec 'rsync -rltgopD temp/ ./ && rm -rf temp'

  # check used database
  run -0 ddev artisan about
  assert_output --partial "sqlite"

  # ddev restart switches .env to MariaDB
  run -0 ddev restart -y

  run -0 ddev artisan migrate --no-interaction

  _extra_info

  DDEV_DEBUG=true run -0 ddev launch
  assert_output --partial "FULLURL ${PRIMARY_URL}"

  # validate running project
  run -0 curl -sSfI ${PRIMARY_URL}
  assert_output --partial "HTTP/2 200"

  _assert_page_contains ${PRIMARY_URL} "Laravel"

  # check used database
  run -0 ddev artisan about
  assert_output --partial "mariadb"
}
