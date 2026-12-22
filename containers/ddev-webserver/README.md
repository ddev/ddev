# ddev-webserver Docker image

## Overview

DDEV's ddev-webserver image.

This container image is part of DDEV, and is not typically used stand-alone.

### Features

* Nginx
* Apache
* Many PHP versions (non-EOL versions are bundled by default)
* [Composer](https://getcomposer.org/) (from the production container)
* [PHIVE](https://github.com/phar-io/phive) (from the production container)
* [Blackfire CLI](https://blackfire.io/docs/profiling-cookbooks/profiling-http-via-cli)
* [mailpit](https://github.com/axllent/mailpit)
* npm
* yarn

DDEV installs project-specific utilities in the project image; see
[`project_tools.go`](https://github.com/ddev/ddev/blob/main/pkg/ddevapp/project_tools.go) for which project
types get which utilities. These are not included when running the shared
image directly.

## Instructions

Use [DDEV](https://docs.ddev.com)

### Building and pushing to Docker Hub

See [DDEV docs](https://docs.ddev.com/en/stable/developers/release-management/#pushing-docker-images-with-the-github-actions-workflow)

### Changing the Dockerfile

* Both images are built from the shared `ddev-webserver-base` stage. Its layers go from the least to the most frequently changed, so users download only the layers that a release changes. Keep new steps in that order, and put steps that only one image needs in that image's own stage. Each image copies `ddev-webserver-base-scripts` after its own packages, so a change to `start.sh` doesn't rebuild them.
* Every tool downloaded outside apt has a pinned version and a sha256 in the download stages at the top of the Dockerfile. To update a tool, change its version `ARG` and its checksums.
* Before and after a change, run `tests/image-manifest.sh <image>` on both builds and diff the output. It lists every file with its mode, owner and checksum, plus the packages, PHP modules and settings, tool versions, and image config.

### Running

To run the container by itself:

```bash
docker run -it --rm ddev/ddev-webserver:<tag> bash
```

## Source

[ddev-webserver](https://github.com/ddev/ddev/tree/main/containers/ddev-webserver)

## Maintained by

The [DDEV Maintainers](https://github.com/ddev)

## Where to get help

* [DDEV Community Discord](https://ddev.com/s/discord)

## Where to file issues

<https://github.com/ddev/ddev/issues>

## Documentation

* <https://docs.ddev.com/>
* <https://ddev.com/>

## What is DDEV?

[DDEV](https://github.com/ddev/ddev) is an open source tool for launching local web development environments in minutes. It supports PHP and Node.js.

These environments can be extended, version controlled, and shared, so you can take advantage of a Docker workflow without Docker experience or bespoke configuration. Projects can be changed, powered down, or removed as easily as they’re started.

## License

View [license information](https://github.com/ddev/ddev/blob/main/LICENSE) for the software contained in this image.

As with all Docker images, these likely also contain other software which may be under other licenses (such as Bash, etc from the base distribution, along with any direct or indirect dependencies of the primary software being contained).

As for any pre-built image usage, it is the image user's responsibility to ensure that any use of this image complies with any relevant licenses for all software contained within.
