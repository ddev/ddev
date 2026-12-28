# Defining Additional Services with Docker Compose

This page covers how DDEV merges custom `docker-compose.*.yaml` files and the
conventions your service definitions should follow (labels, container naming,
the `build:`/`-built` tag pattern, port exposure, and more).

For guidance on
*when* to write a custom service instead of using an add-on, the `x-ddev`
extension field, and a gallery of worked examples, see
[Custom Docker Compose Services](custom-docker-services.md).

## Prerequisite

Much of DDEV’s customization ability and extensibility comes from leveraging features and functionality provided by [Docker](https://docs.docker.com/) and [Docker Compose](https://docs.docker.com/compose/overview/). Some working knowledge of these tools is required in order to customize or extend the environment DDEV provides.

There are [many examples of custom docker-compose files](https://github.com/ddev/ddev-contrib#additional-services-added-via-docker-composeserviceyaml). The best examples are in the many available maintained DDEV add-ons.

## Background

Under the hood, DDEV uses a private copy of docker-compose to define and run the multiple containers that make up the local environment for a project. `docker-compose` (also called `docker compose`) supports defining multiple compose files to facilitate sharing Compose configurations between files and projects, and DDEV is designed to leverage this ability.

To add custom configuration or additional services to your project, create `docker-compose` files in the `.ddev` directory. DDEV will process any files with the `docker-compose.*.yaml` naming convention and merge them into a full docker-compose file.

!!!warning "Don’t modify `.ddev/.ddev-docker-compose-base.yaml` or `.ddev/.ddev-docker-compose-full.yaml`!"

    The main docker-compose file is `.ddev/.ddev-docker-compose-base.yaml`, reserved exclusively for DDEV’s use. It’s overwritten every time a project is started, so any edits will be lost. If you need to add configuration, use an additional `.ddev/docker-compose.<whatever>.yaml` file instead.

## `docker-compose.*.yaml` Examples

For most HTTP-based services, use `expose` with `HTTP_EXPOSE` and `HTTPS_EXPOSE` environment variables. This approach allows multiple projects to run simultaneously without port conflicts:

```yaml
services:
  dummy-service:
    container_name: "ddev-${DDEV_SITENAME}-dummy-service"
    # These two labels are added automatically since DDEV v1.25.2+
    labels:
      com.ddev.site-name: ${DDEV_SITENAME}
      com.ddev.approot: ${DDEV_APPROOT}
    expose:
      - "9999"
    environment:
      - VIRTUAL_HOST=$DDEV_HOSTNAME
      - HTTP_EXPOSE=9998:9999
      - HTTPS_EXPOSE=9999:9999
```

!!!warning "Avoid using `ports` - it prevents multiple projects from running"

    Direct port binding with `ports` should be avoided for most services because it prevents multiple projects with the same service from running simultaneously. Only use `ports` for non-HTTP services that cannot work through the DDEV router.

**Only use `ports` for non-HTTP services** that must bind directly to localhost, such as database connections or other protocols that cannot be routed through HTTP/HTTPS:

```yaml
services:
  special-service:
    ports:
    - "9999:9999"  # Use only when HTTP routing is not possible
```

### Customizing Existing Services

You can also modify existing DDEV services like the `web` container without adding new services. This is useful for adding environment variables, volumes, or build customizations:

```yaml
services:
  web:
    environment:
      - CUSTOM_ENV_VAR=value
    volumes:
      - ./custom-config:/etc/custom-config:ro
```

For more complex customizations, you can add a custom build stage to an existing service:

```yaml
services:
  web:
    build:
      context: .
      dockerfile_inline: |
        FROM ddev-webserver
        RUN apt-get update && apt-get install -y custom-package
        COPY --chmod=755 custom-script.sh /usr/local/bin/
```

## Confirming docker-compose Configurations

To better understand how DDEV parses your custom docker-compose files, run `ddev utility compose-config` or review the `.ddev/.ddev-docker-compose-full.yaml` file. This prints the final, DDEV-generated docker-compose configuration when starting your project.

## Conventions for Defining Additional Services

When defining additional services for your project, we recommend following these conventions to ensure DDEV handles your service the same way DDEV handles default services.

* The container name should be `ddev-${DDEV_SITENAME}-<servicename>`. This ensures the auto-generated [Traefik routing configuration](./traefik-router.md#project-traefik-configuration) matches your custom service, and that commands like `ddev exec -s <servicename>` find it. Since DDEV v1.25.5, DDEV sets this name automatically and replaces any other `container_name`, except on services with more than one replica. Keep `container_name` in your files if they must also work with older DDEV versions.
* Since DDEV v1.25.5, DDEV sets the service's hostname to `${DDEV_SITENAME}-<servicename>` when you don't set `hostname` yourself, so the prompt in `ddev ssh -s <servicename>` shows a readable name instead of a container ID.
* Provide containers with required labels:

    ```yaml
    services:
      dummy-service:
        image: ${YOUR_DOCKER_IMAGE:-example/example:latest}
        # These two labels are added automatically since DDEV v1.25.2+
        labels:
          com.ddev.site-name: ${DDEV_SITENAME}
          com.ddev.approot: ${DDEV_APPROOT}
    ```

* When using a custom `build` configuration with `dockerfile_inline` or `Dockerfile`, define the `image` with the `-${DDEV_SITENAME}-<servicename>-built` suffix:

    ```yaml
    services:
      dummy-service:
        image: ${YOUR_DOCKER_IMAGE:-example/example:latest}-${DDEV_SITENAME}-dummy-service-built
        build:
          dockerfile_inline: |
            ARG YOUR_DOCKER_IMAGE="scratch"
            FROM $${YOUR_DOCKER_IMAGE}
            # ...
          args:
            YOUR_DOCKER_IMAGE: ${YOUR_DOCKER_IMAGE:-example/example:latest}
    ```

    DDEV pulls the base image, `example/example:latest`, before the build, so the project can start in [offline mode](../usage/offline.md). The base needs a tag, such as `debian:stable` rather than `debian`. The service name keeps two services built from the same base image from overwriting each other's image. To pull other images, such as a `FROM` written in the Dockerfile, use [`x-ddev.pull-images`](custom-docker-services.md#service-with-a-custom-build).

* Exposing ports for service: you can expose the port for a service to be accessible as `projectname.ddev.site:portNum` while your project is running. This is achieved by the following configurations for the container(s) being added:

    * Define only the internal port in the `expose` section for docker-compose; use `ports:` only if the port will be bound directly to `localhost`, as may be required for non-HTTP services.

    * To expose a web interface to be accessible over HTTP, define the following environment variables in the `environment` section for docker-compose:

        * `VIRTUAL_HOST=$DDEV_HOSTNAME` This is a comma-separated list of all the project's hostnames. For a subdomain, use `VIRTUAL_HOST=mysubdomain.${DDEV_SITENAME}.${DDEV_TLD}`, and see [Using a Hostname Without a Port](#using-a-hostname-without-a-port). You can also specify an arbitrary hostname like `VIRTUAL_HOST=extra.ddev.site`.
        * `HTTP_EXPOSE=portNum` The `hostPort:containerPort` convention may be used here to expose a container’s port to a different external port. To expose multiple ports for a single container, define the ports as comma-separated values.
        * `HTTPS_EXPOSE=<exposedPortNumber>:portNum` This will expose an HTTPS interface on `<exposedPortNumber>` to the host (and to the `web` container) as `https://<project>.ddev.site:exposedPortNumber`. To expose multiple ports for a single container, use comma-separated definitions, as in `HTTPS_EXPOSE=9998:80,9999:81`, which would expose HTTP port 80 from the container as `https://<project>.ddev.site:9998` and HTTP port 81 from the container as `https://<project>.ddev.site:9999`.

### Using a Hostname Without a Port

To serve a container on its own hostname, set `VIRTUAL_HOST` to that hostname, and map the router's ports `80` and `443` to the container's port. This service answers on `https://dummy.<project>.ddev.site`:

```yaml
services:
  dummy-service:
    image: ${YOUR_DOCKER_IMAGE:-example/example:latest}
    expose:
      - "9999"
    environment:
      - VIRTUAL_HOST=dummy.${DDEV_SITENAME}.${DDEV_TLD}
      - HTTP_EXPOSE=80:9999
      - HTTPS_EXPOSE=443:9999
```

* If the project uses other [router ports](../configuration/config.md#router_http_port), use `${DDEV_ROUTER_HTTP_PORT}` and `${DDEV_ROUTER_HTTPS_PORT}` instead of `80` and `443`.
* Don't use `dummy.$DDEV_HOSTNAME`. When the project has several hostnames, only the first one in the list gets the subdomain, and the service competes with the main site for the others.
* A wildcard in the project's `additional_hostnames`, such as `*.${DDEV_SITENAME}`, wins over the service's hostname.

For a server inside the `web` container, use [`web_extra_exposed_ports`](customization-extendibility.md#using-a-hostname-instead-of-a-port).

## Interacting with Additional Services

[`ddev exec`](../usage/commands.md#exec), [`ddev ssh`](../usage/commands.md#ssh), and [`ddev logs`](../usage/commands.md#logs) interact with containers on an individual basis.

By default, these commands interact with the `web` container for a project. All of these commands, however, provide a `--service` or `-s` flag allowing you to specify the service name of the container to interact with. For example, if you added a service to provide Apache Solr, and the service was named `solr`, you would be able to run `ddev logs --service solr` to retrieve the Solr container’s logs.

<a name="third-party-services-may-need-to-trust-ddev-webserver"></a>
<a name="option-1-use-http-between-containers"></a>
<a name="option-2-ignore-tls-errors"></a>
<a name="option-3-make-the-container-trust-ddevs-certificate-authority"></a>

## HTTPS Between Services

A service in a `.ddev/docker-compose.*.yaml` file can call the `web` container, or another project, over HTTPS. Since DDEV v1.26.0, it trusts DDEV's `mkcert` certificate authority (CA) without any setup. Before each container starts, DDEV adds the CA to the system CA bundle, to any bundle that `CURL_CA_BUNDLE`, `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, or `GIT_SSL_CAINFO` names, and to `NODE_EXTRA_CA_CERTS`.

This covers cURL, wget, PHP, Python, Ruby, Go, and Node.js on Debian, Ubuntu, Alpine, Arch, distroless, Fedora, RHEL, and openSUSE images. Software with a trust store of its own needs one more step, with the CA at `/usr/local/lib/ddev/mkcert/rootCA.pem`:

| Software | Setup |
| --- | --- |
| Chrome or Chromium | Run `mkdir -p $HOME/.pki/nssdb && certutil -d sql:$HOME/.pki/nssdb -A -t "C,," -n ddev -i /usr/local/lib/ddev/mkcert/rootCA.pem` in a [`post-start` hook](../configuration/hooks.md#exec-execute-a-shell-command-in-a-container-defaults-to-web-container) |
| Firefox | Add `/etc/firefox/policies/policies.json` to the image, with `{"policies": {"Certificates": {"Install": ["/usr/local/lib/ddev/mkcert/rootCA.pem"]}}}` |
| Java in `eclipse-temurin` images | Set `USE_SYSTEM_CA_CERTS=1` in the service's `environment` |
| Java in other images | Run `keytool -importcert -cacerts -storepass changeit -noprompt -alias ddev -file /usr/local/lib/ddev/mkcert/rootCA.pem` as `root` in a [`post-start` hook](../configuration/hooks.md#exec-execute-a-shell-command-in-a-container-defaults-to-web-container), as in the example below |
| Python `requests` or `httpx` with `certifi` | Set `REQUESTS_CA_BUNDLE` or `SSL_CERT_FILE` to the system bundle, such as `/etc/ssl/certs/ca-certificates.crt` |

For example, for a service named `java`:

```yaml
# .ddev/config.java.yaml
hooks:
  post-start:
    - exec: keytool -list -cacerts -storepass changeit -alias ddev >/dev/null || keytool -importcert -cacerts -storepass changeit -noprompt -alias ddev -file /usr/local/lib/ddev/mkcert/rootCA.pem
      service: java
      user: root
```

DDEV skips services with `read_only: true`, and doesn't change files on volumes or bind mounts. To skip another service, set [`x-ddev.omit-ddev-certificates`](custom-docker-services.md#omitting-ddevs-certificate-authority-from-a-service) to `true`.

Without the CA, for example with `use_letsencrypt` or without `mkcert` on the host, use HTTP between the containers, or configure the service to ignore certificate errors, as `curl --insecure` does.

## Matching Container User to Host User

When mounting host directories for file editing, it's often necessary to align container user permissions with those of the host user. This prevents ownership or permission mismatches when files are created or modified inside the container.

### Option 1: Run as the Host User

The simplest way is to run the container using the same UID and GID as the host user. DDEV automatically provides these values through its [environment variables](./custom-commands.md#environment-variables-provided) `DDEV_UID` and `DDEV_GID`.

```yaml
# .ddev/docker-compose.example.yaml
services:
  example:
    container_name: ddev-${DDEV_SITENAME}-example
    image: ${YOUR_DOCKER_IMAGE:-example/example:latest}
    # These two labels are added automatically since DDEV v1.25.2+
    labels:
      com.ddev.approot: ${DDEV_APPROOT}
      com.ddev.site-name: ${DDEV_SITENAME}
    restart: 'no'
    # Run the container as the same user/group as the host
    user: "${DDEV_UID}:${DDEV_GID}"
    volumes:
      - .:/mnt/ddev_config
      # Mount the project root to /var/www/html inside the container
      - ../:/var/www/html
```

### Option 2: Create Matching User Inside Container

If you need a more sophisticated user setup, similar to what `ddev-webserver` uses, you can create a user inside the container during the build process that matches the host user's UID and GID.

```yaml
# .ddev/docker-compose.example.yaml
services:
  example:
    container_name: ddev-${DDEV_SITENAME}-example
    image: ${YOUR_DOCKER_IMAGE:-example/example:latest}-${DDEV_SITENAME}-example-built
    build:
      context: example
      args:
        YOUR_DOCKER_IMAGE: ${YOUR_DOCKER_IMAGE:-example/example:latest}
        username: ${DDEV_USER}
        uid: ${DDEV_UID}
        gid: ${DDEV_GID}
    # These two labels are added automatically since DDEV v1.25.2+
    labels:
      com.ddev.approot: ${DDEV_APPROOT}
      com.ddev.site-name: ${DDEV_SITENAME}
    restart: 'no'
    # Run the container as the same user/group as the host
    user: "${DDEV_UID}:${DDEV_GID}"
    volumes:
      - .:/mnt/ddev_config
      # Mount the project root to /var/www/html inside the container
      - ../:/var/www/html
```

And the corresponding `Dockerfile`:

```Dockerfile
# .ddev/example/Dockerfile
ARG YOUR_DOCKER_IMAGE="scratch"
FROM $YOUR_DOCKER_IMAGE
# Switch to root if needed (skip if already root)
USER root
# Accept build arguments for user creation
ARG username
ARG uid
ARG gid
# Ensure tty group exists
RUN getent group tty || groupadd tty
# Create group and user, trying multiple methods for compatibility
RUN (groupadd --gid "$gid" "$username" || groupadd "$username" || true) && \
    (useradd -G tty -l -m -s "/bin/bash" --gid "$username" --comment '' --uid "$uid" "$username" || \
    useradd -G tty -l -m -s "/bin/bash" --gid "$username" --comment '' "$username" || \
    useradd -G tty -l -m -s "/bin/bash" --gid "$gid" --comment '' "$username" || \
    useradd -G tty -l -m -s "/bin/bash" --comment '' "$username")
# Switch to the created user
USER "$username"
```

## Optional Services

Services in named Docker Compose profiles will not automatically be started on `ddev start`. This is useful when you want to define a service that is not always needed, but can be started by an additional command when it is time to use it. In this way, it doesn't use system resources unless needed. In this example, the `busybox` container will only be started if the `busybox` profile is requested, for example with `ddev start --profiles=busybox`. More than one service can be labeled for a single Docker Compose profile.

!!!tip "Run `ddev start --profiles='*'` to start all defined profiles."

```yaml
services:
  busybox:
    image: busybox:stable
    command: tail -f /dev/null
    profiles:
      - busybox
    container_name: ddev-${DDEV_SITENAME}-busybox
    # These two labels are added automatically since DDEV v1.25.2+
    labels:
      com.ddev.site-name: ${DDEV_SITENAME}
      com.ddev.approot: ${DDEV_APPROOT}
```

`ddev restart --profiles=busybox` restarts the project with the profile started. Once it's running, `ddev restart --service=busybox` restarts only that service.

An optional service's image is pulled or built only when its profile starts, so profiles you don't use don't slow down `ddev start`. On a running project, a profile whose services only use `image:` starts without touching the other services. A profile with a `build:` service starts with a full `ddev start`, which builds its image using the build cache, so Dockerfile and `.ddev/docker-compose.*.yaml` changes are picked up.

`ddev start --no-cache` and `ddev restart --no-cache` rebuild without the cache the images of the services they start and of any profile whose image was built before, so a profile started later doesn't run a stale image.

`--profiles` replaces any `COMPOSE_PROFILES` setting. Without `--profiles`, `COMPOSE_PROFILES` in the environment or in `.ddev/.env` selects the profiles started along with the project. A service whose `depends_on` names a service in another profile needs both profiles, for example `ddev start --profiles=first,second`.
