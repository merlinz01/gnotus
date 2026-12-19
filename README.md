# Gnotus

![logo](/icon.svg)

Gnotus is an open-source, permissively licensed, and self-hosted knowledge-base software
for both public and internal documentation.

![License](https://img.shields.io/github/license/merlinz01/gnotus)
![Contributors](https://img.shields.io/github/contributors/merlinz01/gnotus)
![Repo Size](https://img.shields.io/github/repo-size/merlinz01/gnotus)
![Top Language](https://img.shields.io/github/languages/top/merlinz01/gnotus)

![CI Build](https://img.shields.io/github/actions/workflow/status/merlinz01/gnotus/build.yml?branch=main)
![GitHub Issues](https://img.shields.io/github/issues/merlinz01/gnotus)
![GitHub Closed Pull Requests](https://img.shields.io/github/issues-pr-closed/merlinz01/gnotus)
![Last Commit](https://img.shields.io/github/last-commit/merlinz01/gnotus)

![Docker Pulls](https://img.shields.io/docker/pulls/merlinz01/gnotus)
![GitHub Stars](https://img.shields.io/github/stars/merlinz01/gnotus?style=flat)
![GitHub Forks](https://img.shields.io/github/forks/merlinz01/gnotus?style=flat)

## Table of Contents

- [Features](#features)
- [Deployment](#deployment)
- [Development](#development)
- [License](#license)

## Features

- Light-weight server-rendered pages with fast in-page navigation,
  built with Go and plain JavaScript (no frontend build step).
- A single self-contained server binary, with SQLite for storage
- Browser caching for fast page loads
- In-app document creation and editing
- Markdown document format
- Upload management for images and other files
- Optimized for search engine indexing
- Supports both light and dark mode
- Responsive design for mobile, desktop, and print
- Customizable site branding with colors and logo
- Automatic table of contents generation
- Document history with the ability to revert to previous versions
- Public and private documents
- Full-text search, including in private documents
- In-app user management with various user roles

## Deployment

The recommended way to install Gnotus is with Docker Compose.

1. **Download the Docker Compose file**

   ```bash
   curl -L https://raw.githubusercontent.com/merlinz01/gnotus/main/compose.yml -o compose.yml
   ```

   This will download the `compose.yml` file to your current directory.
   It includes the Caddy configuration, which needs Docker Compose 2.23 or later.

1. **Configure the environment variables**

   Create a `.env` file in the same directory as `compose.yml` with the following content:

   ```ini
   # .env

   # The domain name of your Gnotus instance.
   # If you are serving Gnotus on a public domain, set this to your domain name.
   CADDY_DOMAIN=my.domain.com
   # The email address to use for Let's Encrypt registration.
   # This is required for the Caddy service to obtain SSL certificates.
   CADDY_EMAIL=me@example.com
   # GNOTUS_BASE_URL is the base URL of your Gnotus instance.
   # If you are serving Gnotus on a public domain, set this to your domain name.
   GNOTUS_BASE_URL=https://my.domain.com
   # The secret key for the backend and search services.
   # This must be changed to a long, securely generated random string,
   # for example the output of `openssl rand -base64 32`.
   SECRET_KEY=your-secret-key
   ```

   The backend accepts other settings as environment variables prefixed with `GNOTUS_`
   (see `internal/config/config.go` for the available options).
   Add them to the `environment` section of the `gnotus` service in `compose.yml`.

1. **Start the services**

   ```bash
   docker compose up -d
   ```

   This will download the necessary Docker images, and start everything for you.

1. **Create the initial admin user**

   After the services are up and running, you can create the initial admin user by running the following command:

   ```bash
   docker compose exec gnotus gnotus create-user
   ```

   Follow the prompts to set up your admin user.

1. **Access the application**

   You can now access the Gnotus application at `http://localhost` (or your configured domain if you set it up for public access).

   You can log in with the admin user you just created.
   Then go to **Administration > Search Index** and click **Rebuild Index** to set up the search index.
   Do the same after restoring a backup, or if search results are missing or out of date.

1. (Optional) **Configure IPv6**

   If your server is reachable via IPv6, it is recommended to configure IPv6 in Docker
   so that logging and rate limiting work correctly.
   (If you don't do this, Gnotus will see all IPv6 requests as coming
   from the internal Docker gateway, which will mean that all IPv6 requests
   will be rate-limited as if they were all from the same IP address.)

   To do this, add the following line to your Docker daemon configuration file (usually located at `/etc/docker/daemon.json`):

   ```json
   {
     "ip6tables": true
   }
   ```

   Then restart the Docker service (you may want to stop the Docker Compose services first):

   ```bash
   sudo systemctl restart docker
   ```

   Create a new file `compose.override.yml` in the same directory as `compose.yml` with the following content:

   ```yaml
   networks:
     default:
       enable_ipv6: true
       ipam:
         config:
           - subnet: <your_ipv6_subnet>
             # e.g. "2001:db8:1::/64"
   ```

   Replace `<your_ipv6_subnet>` with your actual IPv6 subnet.

   Finally, restart the Docker Compose services:

   ```bash
   docker compose down
   docker compose up -d
   ```

   Now Gnotus should be able to correctly log and rate limit IPv6 requests.

1. (Optional) **Allow embedding documents in other sites**

   Add `?embed=1` to a document's URL to show just its content, without the header and sidebar.
   To let other sites show these pages in an `<iframe>`, list the sites in the
   `GNOTUS_FRAME_ANCESTORS` environment variable, as a JSON list of CSP sources:

   ```yaml
   - GNOTUS_FRAME_ANCESTORS=["https://example.com", "https://*.example.com"]
   ```

   Only the `?embed=1` versions of document pages and the home page can be embedded.
   Links in an embedded page open in the embedding page's window,
   so if the `<iframe>` has a `sandbox` attribute, it needs
   `allow-top-navigation-by-user-activation` for links to work.

## Upgrading

> [!NOTE]
> The published compose.yml now uses the official Caddy container image,
> a new Gnotus container name, and different service names.
> Previous deployments must be updated to continue receiving security updates and bug fixes.
> To upgrade, run the following commands in the root directory of your Gnotus deployment:
>
> ```bash
> docker compose down
> curl -L https://raw.githubusercontent.com/merlinz01/gnotus/main/compose.yml -o compose.yml
> docker compose up -d
> ```

To upgrade your Gnotus instance, simply run the following commands in the root directory of your Gnotus deployment:

```bash
docker compose pull
docker compose up -d
```

This will pull the latest images and restart the services with the new versions.
See the [changelog](CHANGELOG.md) or the [releases](https://github.com/merlinz01/gnotus/releases)
for what changed in each version, and run `docker compose exec gnotus gnotus version`
to see which version you are running.
The server applies any pending database migrations when it starts.
Before it changes the database, it copies it next to the original,
to a file like `data/gnotus.db.backup-20260102-150405` (the time is in UTC).
To go back to the previous version, stop Gnotus, replace `data/gnotus.db` with the backup,
and start the previous image.
Backups are kept until you delete them.

> [!NOTE]
> Gnotus was rewritten in Go. The Go version takes over the database of the Python version,
> from any release, and logged-in users stay logged in. Its first migrations are ports of
> the Python version's, and it skips the ones the Python version recorded in its `aerich` table.
> It then removes that table, so the Python version can't be run on the database afterwards,
> only on the backup made before the upgrade.
> To go back to the Python version, restore the backup as above and set the `gnotus` service's
> image in `compose.yml` to `docker.io/merlinz01/gnotus:python`, the last Python release.
> Uploaded files aren't part of the backup, but the upgrade doesn't change them.
> You may also want to back up the whole `data` directory yourself before upgrading.

### Versions

Gnotus follows [Semantic Versioning](https://semver.org).
The `merlinz01/gnotus` image has these tags:

- `0`, `0.1` or `0.1.2`: the latest release with that major version, minor version, or exactly that version.
  While Gnotus is at 0.x, a new minor version may need you to do something when you upgrade,
  so `compose.yml` uses the minor version, like `0.1`, and upgrading gets only fixes.
  To move to a new minor version, check the [changelog](CHANGELOG.md) and change the tag in `compose.yml`.
- `latest`: the latest release.
- `edge`: the latest build of the main branch, which may not be ready for use.

## Development

### (Recommended) With Docker Compose

If you want to develop Gnotus, the recommended way is to use Docker Compose to set up the development environment.
Simply run the following command in the root directory of the project:

```bash
docker compose -f compose.dev.yml up --build
# Add the `-d` flag to run in the background
```

This will start the backend and the search service in development mode.
On startup, the backend applies any pending database migrations.
To index the documents for search, go to **Administration > Search Index** and click **Rebuild Index**.
The app will be available at `http://localhost:5173`.
Changes to the templates, styles and scripts are picked up on the next page load;
after changing Go code, restart the backend with `docker compose -f compose.dev.yml restart backend`.
If you want to override settings, you can set them as environment variables in a `.env` file in the project root.

To run management commands in the backend service, use:

```bash
docker compose -f compose.dev.yml exec backend go run ./cmd/gnotus <command>
```

### Without Docker Compose

1. **Install Go**

   Gnotus needs [Go](https://go.dev/dl/) 1.27.5 or later.

1. **Configure environment**

   Settings are read from environment variables prefixed with `GNOTUS_`,
   which you can put in a `.env` file in the project root.
   See `internal/config/config.go` for the available options.
   For local development over HTTP, set `GNOTUS_SESSION_HTTPS_ONLY=false` and `GNOTUS_SESSION_COOKIE=session`,
   and set `GNOTUS_DEV_DIR=.` to serve the templates, styles and scripts from the project directory,
   picking up changes without rebuilding.

1. **(Optional) Start Meilisearch**

   If you want to test the full-text search functionality, you can run Meilisearch in a Docker container.
   This is optional, as Gnotus can run without it with the `GNOTUS_DISABLE_SEARCH` environment variable set to `true`.
   Note that disabling search will prevent you from using the search functionality in the app
   and will cause the search index to become out of sync with the documents if previously indexed.

   ```bash
   docker run -d --name meilisearch -p 7700:7700 getmeili/meilisearch:v1.15
   ```

   Make sure to set the `GNOTUS_MEILISEARCH_URL` and `GNOTUS_MEILISEARCH_API_KEY` environment variables to connect to Meilisearch.

   To index all documents in Meilisearch, go to **Administration > Search Index** in the app, or use the following command:

   ```bash
   go run ./cmd/gnotus index
   ```

1. **Run the server**

   ```bash
   go run ./cmd/gnotus serve -addr :8000
   ```

   The app will be available at `http://localhost:8000`.
   Create a user with `go run ./cmd/gnotus create-user`.

1. **Run the tests, the linter and the vulnerability check**

   ```bash
   go test ./...
   golangci-lint run ./...
   go tool -modfile=tools/go.mod govulncheck ./...
   ```

### Management commands

The `gnotus` binary runs the server by default, and has these other commands:

- `gnotus migrate` brings the database schema up to date (the server also does this when it starts).
- `gnotus create-user` creates a user, prompting for the details not given as options.
- `gnotus dump -dir <dir>` (or `-zip <file>`, or `-single-file <file>`) exports the documents as Markdown files,
  optionally with `-revisions`, `-attachments`, or only the `-public` documents.
- `gnotus index` rebuilds the search index.
- `gnotus version` prints the version.

### Project layout

The server serves both the API (under `/api`) and the pages:

- `cmd/gnotus/` is the command-line entry point.
- `internal/server/` has the API and page handlers, and renders the pages with the templates in `internal/server/templates/`.
  Each page is also available as a partial (with `?_partial=1`) containing just its content.
- `internal/store/` keeps the data in SQLite; its `migrations/` subfolder has the schema migrations,
  starting with ports of the Python version's aerich migrations.
- `internal/markdown/` renders the documents' Markdown to sanitized HTML.
- `internal/search/` indexes and searches the documents with Meilisearch.
- `static/app.js` swaps the page partials into the page when navigating,
  caches them for instant repeat visits, and implements the interactive parts of the pages.
  It is served as-is, without a build step.
- `static/css/` contains the styles, which the server bundles into one stylesheet.
- `compose.yml` defines the services for deployment with Docker Compose.

The static files are built into the binary, along with the templates.

The JavaScript and CSS are formatted with [Prettier](https://prettier.io) using the configuration in `.prettierrc.json`.

### Releasing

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

## License

Gnotus is licensed under the MIT License.
See [LICENSE.txt](LICENSE.txt) for details.
