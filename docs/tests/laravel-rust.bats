#!/usr/bin/env bats

setup() {
  PROJNAME=my-laravel-rust-site
  load 'common-setup'
  _common_setup
}

# executed after each test
teardown() {
  _common_teardown
}

@test "Laravel Rust quickstart with $(ddev --version)" {
  run -0 mkdir -p my-laravel-rust-site
  cd my-laravel-rust-site

  run -0 ddev config --project-type=generic --webserver-type=generic \
    --database=postgres:18 --webimage-extra-packages=gcc,libc6-dev
  # DDEV passes CI from the host, and laravel-vite-plugin refuses to start Vite in CI
  run -0 ddev config --web-environment-add=LARAVEL_BYPASS_ENV_CHECK=1

  cat <<'EOF' > .ddev/web-build/Dockerfile.laravel-rust
COPY --from=rust:1 /usr/local/rustup /usr/local/rustup
COPY --from=rust:1 /usr/local/cargo/bin /usr/local/cargo/bin
RUN curl --fail -sSL https://laravel.com/install.sh \
    | LARAVEL_CLI_UNMANAGED_INSTALL=/usr/local/bin sh \
    && echo 'export PATH="$PATH:/usr/local/cargo/bin"' > /etc/bashrc/laravel-rust.bashrc
EOF
  cat <<'EOF' > .ddev/config.laravel-rust.yaml
web_environment:
    - APP_URL=${DDEV_PRIMARY_URL}
    - CARGO_HOME=/mnt/ddev-project-cache/cargo
    - DATABASE_URL=postgres://db:db@db/db?sslmode=disable
    - RUSTUP_HOME=/usr/local/rustup
    - SERVER_HOST=0.0.0.0
web_extra_daemons:
    - name: "laravel"
      command: "laravel dev"
      directory: /var/www/html
web_extra_exposed_ports:
    - name: "laravel"
      container_port: 8000
      http_port: 80
      https_port: 443
    - name: "vite"
      container_port: 5173
      http_port: 5172
      https_port: 5173
EOF

  run -0 ddev start -y

  run -0 ddev exec laravel new --help
  assert_output --partial "--rust"

  run -0 ddev exec laravel new temp --rust

  run -0 ddev exec 'rsync -rltgopD temp/ ./ && rm -rf temp'

  run -0 ddev exec sed -i \
      -e "s/host: 'localhost',/host: '0.0.0.0',/" \
      -e "/host: '0.0.0.0',/a\        origin: process.env.DDEV_PRIMARY_URL_WITHOUT_PORT + ':5173'," \
      -e "/host: '0.0.0.0',/a\        cors: { origin: process.env.DDEV_PRIMARY_URL }," \
      vite.config.ts
  run -0 ddev exec cat vite.config.ts
  assert_output --partial 'cors: { origin: process.env.DDEV_PRIMARY_URL }'

  run -0 ddev exec laravel migrate

  run -0 ddev restart -y

  _extra_info

  DDEV_DEBUG=true run -0 ddev launch
  assert_output --partial "FULLURL ${PRIMARY_URL}"

  # The router answers 502 until Cargo builds the application
  run -0 curl -sSfI --retry 60 --retry-delay 3 --retry-all-errors ${PRIMARY_URL}
  assert_output --partial "HTTP/2 200"

  _assert_page_contains ${PRIMARY_URL} '"component":"Welcome"'

  # The page loads its assets from the Vite dev server, which must allow the DDEV URL
  run -0 ddev exec cat public/hot
  vite_url=${output}
  _assert_page_contains ${PRIMARY_URL} "${vite_url}/@vite/client"
  run -0 curl -sSfI --retry 20 --retry-delay 3 --retry-all-errors -H "Origin: ${PRIMARY_URL}" ${vite_url}/@vite/client
  assert_output --partial "access-control-allow-origin: ${PRIMARY_URL}"

  run -0 ddev psql -c '\dt'
  assert_output --partial "users"
}
