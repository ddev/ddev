# Security policy

## Scope

DDEV is built for local development. Its defaults assume a developer working
with trusted project code, `.ddev/` configuration, and add-ons. Production
hosting and isolation between mutually untrusted users are outside DDEV's
intended use.

Please report security issues that affect developers using DDEV as intended.
Examples include unintended network exposure, unauthorized access to host files
or credentials, and tampering with DDEV releases or container images. DDEV
supports opt-in sharing. An issue that exposes more than the developer intended
to share is worth reporting.

Using documented credentials for a local development database, running hooks
from trusted project configuration, and serving a site on a network interface
the developer explicitly enabled are expected behaviors.

Report vulnerabilities specific to an application running in DDEV or to a
third-party add-on or tool to its maintainers. If DDEV's own configuration or
integration causes the security impact, report it privately to DDEV.

For a vulnerability in a dependency shipped with DDEV, include the advisory ID
if available, the affected component and version, and how the issue affects a
DDEV user. For container findings, include the image tag. If you're unsure
whether a finding is in scope, report it privately and describe the potential
impact.

## Reporting a vulnerability

Use **Report a vulnerability** on the [DDEV security page][security]. Keep
potential vulnerabilities out of public issues, discussions, and chat so
maintainers can review them privately and coordinate disclosure.

Include the affected DDEV version, host OS, and Docker provider. Say whether
the issue affects the [latest stable release][release] if you can check safely.
Describe the setup, whether the issue occurs with defaults or requires specific
settings, what access someone would need, and what they could access or change.
Redact credentials, tokens, and private project data.

[security]: https://github.com/ddev/ddev/security/policy
[release]: https://github.com/ddev/ddev/releases/latest
