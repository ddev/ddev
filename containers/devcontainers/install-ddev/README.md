# Install DDEV

This devcontainer feature installs DDEV in GitHub Codespaces and other devcontainer environments.

## Usage

Add the feature to your `.devcontainer/devcontainer.json`:

```json
{
  "image": "mcr.microsoft.com/devcontainers/base:debian-13",
  "features": {
    "ghcr.io/devcontainers/features/docker-in-docker:2": {
      "version": "latest",
      "moby": false
    },
    "ghcr.io/ddev/ddev/install-ddev:latest": {}
  },
  "forwardPorts": [8080, 8025, 8143]
}
```

`forwardPorts` lists the router ports of the project's web server, Mailpit and XHGui. A feature can't forward ports itself, so they belong in the project's `devcontainer.json`.

The feature automatically:
- Installs DDEV from the apt repository
- Configures environment variables (`DDEV_XDG_CONFIG_HOME`, `IN_DEVCONTAINER`)
- Installs mkcert binary (DDEV will generate certificates as needed)
- Fixes `/workspaces` permissions for config storage
- Verifies installation with `ddev version`

**Note:** The feature does not run `mkcert -install` because:
- In Codespaces, the browser runs on your host machine, not in the container
- Installing CA certificates in the container doesn't help the remote browser
- Codespaces provides HTTPS URLs via port forwarding, not mkcert; DDEV shows those URLs and its router rewrites the request headers to match them
- DDEV functions properly without trusted certificates

## Testing the Feature

To test local changes to this feature before publishing:

1. Create a test devcontainer configuration that references the local feature:

    ```json
    {
      "image": "mcr.microsoft.com/devcontainers/base:debian-13",
      "features": {
        "ghcr.io/devcontainers/features/docker-in-docker:2": {
          "version": "latest",
          "moby": false
        },
        "./path/to/install-ddev": {}
      }
    }
    ```

2. The feature directory must be within the `.devcontainer/` folder (VS Code security requirement)
3. Copy or symlink the feature files into `.devcontainer/install-ddev/`
4. Rebuild the container to test changes

## Development Builds

To use the latest available CI build from `main`, run `ddev utility download-ddev --head` inside the devcontainer. Prepend `$HOME/tmp/ddev-download-ddev/main` to `PATH` in the shell or project setup script that needs to use it. See [Use a DDEV HEAD build](https://docs.ddev.com/en/latest/users/install/ddev-installation/#use-a-ddev-head-build).

To test with a development build of DDEV (from source) instead of the released apt package:

1. Add the Go feature and mount your DDEV source:

    ```json
    {
      "image": "mcr.microsoft.com/devcontainers/base:debian-13",
      "features": {
        "ghcr.io/devcontainers/features/docker-in-docker:2": {
          "version": "latest",
          "moby": false
        },
        "ghcr.io/devcontainers/features/go:1": {
          "version": "latest"
        },
        "./install-ddev": {}
      },
      "containerEnv": {
        "DDEV_BUILD_FROM_SOURCE": "/workspaces/ddev"
      },
      "mounts": [
        "source=/path/to/ddev/source,target=/workspaces/ddev,type=bind"
      ]
    }
    ```

2. When `DDEV_BUILD_FROM_SOURCE` is set and points to a valid DDEV source directory:
   - The stable DDEV is installed from apt during build (fast)
   - During post-create, the mounted checkout is built and its `ddev` and `ddev-hostname` binaries take precedence over the apt binaries
   - Architecture is automatically detected (`amd64`, `arm64`, etc.)

3. To rebuild DDEV manually after making changes:

    ```bash
    cd /workspaces/ddev && make &&
      sudo install -m 0755 .gotmp/bin/linux_"$(dpkg --print-architecture)"/{ddev,ddev-hostname} /usr/local/bin/
    ```

## Files

- `devcontainer-feature.json` - Feature metadata and configuration
- `install.sh` - Executed during container build to install DDEV and dependencies
- `post-create.sh` - Executed after container creation to verify installation and optionally build from source
