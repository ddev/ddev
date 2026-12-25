#!/usr/bin/env bats

setup() {
  PROJNAME=my-django-site
  load 'common-setup'
  _common_setup
}

# executed after each test
teardown() {
  _common_teardown
}

@test "Django quickstart with $(ddev --version)" {
  run -0 mkdir -p ${PROJNAME}
  cd ${PROJNAME}

  run -0 ddev config --project-type=generic --webserver-type=generic \
    --webimage-extra-packages=python3-venv \
    --web-environment-add=DJANGO_SETTINGS_MODULE=mysite.settings \
    --omit-containers=db \
    --disable-upload-dirs-warning \
    --performance-mode=none

  echo django > requirements.txt
  cat <<'EOF' > .ddev/docker-compose.django.yaml
services:
  web:
    build:
      additional_contexts:
        project: ${DDEV_APPROOT}
EOF
  cat <<'EOF' > .ddev/web-build/Dockerfile.django
COPY --from=project --chmod=644 requirements.txt /tmp/requirements.txt
RUN install -d -o "$username" /opt/django \
    && runuser -u "$username" -- python3 -m venv /opt/django \
    && runuser -u "$username" -- /opt/django/bin/pip install --no-cache-dir -r /tmp/requirements.txt \
    && echo 'export PATH="/opt/django/bin:$PATH"' > /etc/bashrc/django.bashrc
EOF
  cat <<'EOF' > .ddev/config.django.yaml
web_extra_daemons:
    - name: "django"
      command: "python manage.py runserver 0.0.0.0:8000"
      directory: /var/www/html
web_extra_exposed_ports:
    - name: "django"
      container_port: 8000
      http_port: 80
      https_port: 443
EOF
  assert_file_exist requirements.txt
  assert_file_exist .ddev/docker-compose.django.yaml
  assert_file_exist .ddev/web-build/Dockerfile.django
  assert_file_exist .ddev/config.django.yaml

  run -0 ddev start -y

  run -0 ddev exec django-admin startproject mysite .

  cat <<'EOF' >> mysite/settings.py

# DDEV: accept the project's hostnames, and detect HTTPS behind the Traefik router
import os
ALLOWED_HOSTS = os.environ["DDEV_HOSTNAME"].split(",")
SECURE_PROXY_SSL_HEADER = ("HTTP_X_FORWARDED_PROTO", "https")
EOF

  run -0 ddev exec python manage.py migrate --noinput

  # Create superuser non-interactively
  run -0 ddev exec "DJANGO_SUPERUSER_PASSWORD=admin python manage.py createsuperuser --username=admin --email=admin@example.com --noinput"

  run -0 ddev restart

  run -0 ddev exec command -v python
  assert_output "/opt/django/bin/python"

  # The appended settings reached the container
  run -0 ddev exec grep -c SECURE_PROXY_SSL_HEADER mysite/settings.py
  assert_output "1"

  _extra_info

  # ddev launch /admin
  DDEV_DEBUG=true run -0 ddev launch /admin
  assert_output --partial "FULLURL ${PRIMARY_URL}/admin"

  # validate running project - check if Django is responding
  run -0 curl -sfI ${PRIMARY_URL}
  assert_line --regexp 'server:.*WSGIServer.*CPython.*'

  # Django's welcome page is shown while DEBUG is on and no URLs are defined
  run -0 _assert_page_contains ${PRIMARY_URL} "The install worked successfully! Congratulations!"

  # The admin redirects to its login page
  run -0 _assert_page_contains -L ${PRIMARY_URL}/admin "Log in | Django site admin"

  # Logging in over HTTPS passes Django's CSRF origin check only with SECURE_PROXY_SSL_HEADER
  cookies=${tmpdir}/cookies.txt
  # Without next=/admin/, Django sends a logged-in user to /accounts/profile/, which does not exist
  run -0 curl -sf -c ${cookies} "${PRIMARY_URL}/admin/login/?next=/admin/"
  csrftoken=$(awk '$6 == "csrftoken" {print $7}' ${cookies})
  run -0 curl -sfL -b ${cookies} -c ${cookies} -H "Origin: ${PRIMARY_URL}" -H "Referer: ${PRIMARY_URL}/admin/login/" \
    -d "csrfmiddlewaretoken=${csrftoken}&username=admin&password=admin" "${PRIMARY_URL}/admin/login/?next=/admin/"
  assert_output --partial "Site administration | Django site admin"
}
