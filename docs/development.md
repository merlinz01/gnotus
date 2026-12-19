# Developing Gnotus

## Running the server

You need [Go](https://go.dev/dl/) 1.27.5 or later. Start the server in development mode with:

```bash
./dev.sh
```

The app will be available at `http://localhost:5173`, and keeps its database and uploads in the `data` directory.
The server applies any pending database migrations when it starts.
Changes to the templates, styles and scripts are picked up on the next page load;
after changing Go code, stop the server with Ctrl+C and start it again.

`dev.sh` sets development settings, like `GNOTUS_DEV_DIR=.` to serve the templates, styles and scripts
from the project directory, and `GNOTUS_SESSION_HTTPS_ONLY=false` for local HTTP.
To override them, set them as environment variables, like `GNOTUS_LOG_LEVEL=INFO ./dev.sh`.
The settings are listed in [Configuration](configuration.md).

`dev.sh` also runs the other [commands](commands.md) with the same settings, like:

```bash
./dev.sh create-user
```

To try things out with sample data, create a separate database and run the server with it:

```bash
GNOTUS_DB_URL=sqlite:./data/sample.db ./dev.sh sample-db
GNOTUS_DB_URL=sqlite:./data/sample.db ./dev.sh
```

## Checks

CI runs these on every push and pull request:

```bash
go test ./...
golangci-lint run ./...
go tool -modfile=tools/go.mod govulncheck ./...
```

It also audits the workflows with [zizmor](https://docs.zizmor.sh) when they change.
The JavaScript and CSS are formatted with [Prettier](https://prettier.io), using `.prettierrc.json`.

## Project layout

The server serves both the API (under `/api`) and the pages:

- `cmd/gnotus/` is the command-line entry point, with the management commands.
- `internal/server/` has the API and page handlers, and renders the pages with the templates in `internal/server/templates/`.
  Each page is also available as a partial (with `?_partial=1`) containing just its content.
- `internal/store/` keeps the data in SQLite; its `migrations/` subfolder has the schema migrations,
  starting with ports of the Python version's aerich migrations.
- `internal/config/` reads the settings.
- `internal/markdown/` renders the documents' Markdown to sanitized HTML.
- `internal/search/` searches the documents with SQLite's full-text search.
  The index is kept up to date by triggers on the documents table.
- `internal/dump/` exports the documents as Markdown files, and `internal/difflib/` compares revisions.
- `internal/signer/` and `internal/password/` sign sessions and hash passwords
  the same way as the Python version, so its logins and passwords keep working.
- `static/app.js` swaps the page partials into the page when navigating,
  caches them for instant repeat visits, and implements the interactive parts of the pages.
  It is served as-is, without a build step.
- `static/css/` contains the styles, which the server bundles into one stylesheet.

The static files and templates are built into the binary.

- `Dockerfile` builds the image, and `compose.yml` runs it behind Caddy for deployment.
- `dev.sh` runs the server with development settings.
- `tools/go.mod` pins the development tools run with `go tool`, like govulncheck.

## Updating pinned versions

Everything the build downloads is pinned to a version and checked against a hash.
Dependabot only opens pull requests for Go modules and actions with known vulnerabilities,
so update the rest by hand, for example before a release:

- **Go:** the `go` lines in `go.mod` and `tools/go.mod`, the `golang` image in `Dockerfile`,
  and `GO_VERSION` and `GO_SHA256` in `.github/actions/setup-go/action.yml`.
  The hashes are listed at <https://go.dev/dl/>.
- **The runtime image:** the `gcr.io/distroless/static-debian13` digest in `Dockerfile`.
- **golangci-lint:** `GOLANGCI_LINT_VERSION` and its hash in `.github/workflows/build.yml`,
  from the release's checksums file.
- **zizmor:** `ZIZMOR_VERSION` and its hash in `.github/workflows/zizmor.yml`.
  Its releases have no checksums file, so the hash is of the downloaded archive.
- **Actions:** the commit hashes after `uses:`, with the version in the comment after them.

Get an image's digest with `docker buildx imagetools inspect <image>:<tag>`.

## Releasing

1. Move the entries under `## [Unreleased]` in `CHANGELOG.md` to a new `## [X.Y.Z] - YYYY-MM-DD` section,
   and update the links at the bottom.
   For a new minor version, also update the image tag in `compose.yml`,
   and start the section with what to do to upgrade.
2. Commit the changelog to main, check that CI passes, then tag and push the release:

   ```bash
   git tag -a vX.Y.Z -m vX.Y.Z
   git push origin vX.Y.Z
   ```

The build workflow then checks that the changelog has the version,
publishes the image as `X.Y.Z`, `X.Y`, `X` and `latest`,
and creates a GitHub release with the changelog's section as its notes.
A prerelease tag like `vX.Y.Z-rc.1` is published only as `X.Y.Z-rc.1`.
