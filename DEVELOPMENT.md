# Developing Gnotus

## Running the server

You need [Go](https://go.dev/dl/) 1.27.5 or later. Start the server in development mode with:

```bash
./dev.sh
```

The app will be available at `http://localhost:5173`.
On startup, the server applies any pending database migrations.
The database and uploads are kept in the `data` directory.
Changes to the templates, styles and scripts are picked up on the next page load;
after changing Go code, stop the server with Ctrl+C and start it again.

`dev.sh` runs any other `gnotus` command with the same settings, for example:

```bash
./dev.sh create-user
```

The commands are listed in the [README](README.md#management-commands).

It sets development settings, like `GNOTUS_DEV_DIR=.` to serve the templates, styles and scripts
from the project directory, and `GNOTUS_SESSION_HTTPS_ONLY=false` for local HTTP.
To override them, set them as environment variables, like `GNOTUS_LOG_LEVEL=INFO ./dev.sh`.
See `internal/config/config.go` for the available settings.

Run the tests, the linter and the vulnerability check with:

```bash
go test ./...
golangci-lint run ./...
go tool -modfile=tools/go.mod govulncheck ./...
```

## Project layout

The server serves both the API (under `/api`) and the pages:

- `cmd/gnotus/` is the command-line entry point.
- `internal/server/` has the API and page handlers, and renders the pages with the templates in `internal/server/templates/`.
  Each page is also available as a partial (with `?_partial=1`) containing just its content.
- `internal/store/` keeps the data in SQLite; its `migrations/` subfolder has the schema migrations,
  starting with ports of the Python version's aerich migrations.
- `internal/markdown/` renders the documents' Markdown to sanitized HTML.
- `internal/search/` searches the documents with SQLite's full-text search.
  The index is kept up to date by triggers on the documents table.
- `static/app.js` swaps the page partials into the page when navigating,
  caches them for instant repeat visits, and implements the interactive parts of the pages.
  It is served as-is, without a build step.
- `static/css/` contains the styles, which the server bundles into one stylesheet.
- `compose.yml` defines the services for deployment with Docker Compose.
- `dev.sh` runs the server with development settings.

The static files are built into the binary, along with the templates.

The JavaScript and CSS are formatted with [Prettier](https://prettier.io) using the configuration in `.prettierrc.json`.

## Releasing

1. Move the entries under `## [Unreleased]` in `CHANGELOG.md` to a new `## [X.Y.Z] - YYYY-MM-DD` section,
   and update the links at the bottom.
   For a new minor version, also update the image tag in `compose.yml`.
2. Commit the changelog to main, then tag and push the release:

   ```bash
   git tag -a vX.Y.Z -m vX.Y.Z
   git push origin vX.Y.Z
   ```

The build workflow then checks that the changelog has the version,
publishes the image as `X.Y.Z`, `X.Y`, `X` and `latest`,
and creates a GitHub release with the changelog's section as its notes.
A prerelease tag like `vX.Y.Z-rc.1` is published only as `X.Y.Z-rc.1`.
