# Security policy

## Reporting a vulnerability

Please report vulnerabilities privately through
[GitHub's private vulnerability reporting](https://github.com/merlinz01/gnotus/security/advisories/new),
not in a public issue or pull request.

Include what an attacker could do, the steps to reproduce it,
and the version you found it in (`gnotus version`, or the image tag).

The report stays private until a fix is released.
The fix is then published with a GitHub security advisory and an entry in the [changelog](CHANGELOG.md),
crediting you unless you'd rather not be named.

## Supported versions

Fixes are released for the latest minor version, like `0.3`,
so the image tag that `compose.yml` uses gets them with `docker compose pull`.
Older versions, and the Python version (the `python` image tag), don't get fixes;
see the [changelog](CHANGELOG.md) for what upgrading involves.

## Scope

Reports about the Gnotus server, its Docker image and the published `compose.yml` are in scope.
Vulnerabilities in Caddy, Go or other dependencies should go to their projects,
unless Gnotus uses them in a way that makes it vulnerable.
