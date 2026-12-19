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
- [Upgrading](#upgrading)
- [Backups](#backups)
- [Management commands](#management-commands)
- [Development](#development)
- [Security](#security)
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
- Built-in full-text search that tolerates typos, including in private documents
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
   # The secret key for the backend.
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
> the `merlinz01/gnotus` image in place of `merlinz01/gnotus-backend`, and different service names.
> `merlinz01/gnotus-backend` is no longer published, and its last version is 0.3.0.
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

## Backups

Everything Gnotus keeps is in the `data` directory: the database `gnotus.db` and the uploaded files in `uploads`.
Don't copy `gnotus.db` while the server is running, as the copy may be inconsistent.
Instead, have the server make a copy of the database:

```bash
docker compose exec gnotus gnotus backup
```

This writes a file like `data/gnotus.db.backup-20260102-150405`.
Copy it and the `uploads` directory to somewhere safe, like another machine,
and then delete it from `data`.
Uploaded files are never changed once written, so the `uploads` directory can be copied at any time.

To restore a backup, stop Gnotus with `docker compose down`, replace `data/gnotus.db` with the backup,
delete `data/gnotus.db-wal` and `data/gnotus.db-shm` if they exist,
copy back the `uploads` directory, and start it again.

The files in `data` are owned by the user Gnotus runs as, so you may need `sudo` to delete them.

## Management commands

The `gnotus` binary runs the server by default, and has these other commands,
which you can run in a deployment with `docker compose exec gnotus gnotus <command>`:

- `gnotus migrate` brings the database schema up to date (the server also does this when it starts).
- `gnotus create-user` creates a user, prompting for the details not given as options.
- `gnotus dump -dir <dir>` (or `-zip <file>`, or `-single-file <file>`) exports the documents as Markdown files,
  optionally with `-revisions`, `-attachments`, or only the `-public` documents.
- `gnotus index` rebuilds the search index.
- `gnotus backup` copies the database, even while the server is running (see [Backups](#backups)).
- `gnotus healthcheck` checks that the server is up and can read the database,
  for the health check in `compose.yml`, whose status `docker compose ps` shows.
- `gnotus version` prints the version.

## Development

See [DEVELOPMENT.md](DEVELOPMENT.md) for how to run Gnotus from source, the project layout and how to release.

## Security

Please report vulnerabilities privately, as described in [SECURITY.md](SECURITY.md).

## License

Gnotus is licensed under the MIT License.
See [LICENSE.txt](LICENSE.txt) for details.
