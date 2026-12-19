# Changelog

All notable changes to Gnotus are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and Gnotus follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.4.0] - 2026-12-19

To upgrade, change the image tag in your `compose.yml` to `0.4`, then run these commands
in your deployment's directory:

```bash
docker compose pull
docker compose up -d
```

Programs that use the API may need changes: JSON bodies must be sent with
`Content-Type: application/json`, values must have the right JSON type,
and validation errors have a new format (see Changed and Security below).

### Added

- Images can be sized by ending their alt text with `|` and a width in pixels,
  like `![diagram|300](url)`, or a size of `small`, `medium` or `large`
  for 25%, 50% or 75% of the content width. The editor has a choice of size for inserted images.
- Admins can log a user out on all their devices and browsers, as after losing a device,
  with the "Log out" button on the Users page.
- Single sign-on with an OpenID Connect provider, like Authentik, Keycloak or Google,
  set up with the `GNOTUS_OIDC_*` settings. Existing users log in with it when their username
  matches the provider's; see [Single sign-on](docs/configuration.md#single-sign-on).
- Task lists, like `- [ ] To do` and `- [x] Done`, show checkboxes in place of the bullets,
  as on GitHub. The checkboxes can't be ticked on the page; edit the document to change them.
  Documents saved before show them once they're saved again.
- Alerts, as on GitHub: a quote whose first line is `[!NOTE]`, `[!TIP]`, `[!IMPORTANT]`,
  `[!WARNING]` or `[!CAUTION]` is shown as a colored box with that title and an icon.
  Documents saved before show them once they're saved again.
- Admins can add custom CSS to every page, on the Settings page. It isn't used on the
  Settings page itself, so CSS that breaks the layout can always be fixed there.
- Admins can publish an [llms.txt](https://llmstxt.org) on the Settings page. `/llms.txt` lists
  the public documents with their summaries and links to their Markdown, and `/llms-full.txt`
  has all of their text in one file.
- `gnotus sample-db` creates a new database with fictional sample users, documents, revisions,
  uploads and a share link, for trying out or testing Gnotus.

### Changed

- API validation errors are a single message, like
  `{"detail": "parent_id: must be an integer"}`, in place of a list of objects in Pydantic's format,
  and no longer repeat the values sent. JSON values must have the right type:
  numbers in strings like `"5"` and booleans like `1` or `"yes"` are no longer accepted.
- The only active admin can't be deleted, deactivated or made a non-admin,
  so there's always someone who can manage the users and settings.
- Usernames can be at most 50 characters long, document titles 255 and the site name 100,
  and titles and the site name can't be empty.
- Code is easier to read: inline code and code blocks use the text color instead of the
  secondary color, at a size that matches the text around them, and keys written as `<kbd>`
  look like keys.
- Tables are easier to read: a table too wide for the page scrolls sideways instead of
  splitting words and numbers, the header has dark text on a light background instead of white on
  the secondary color, columns have lines between them, numbers line up, cells are aligned to
  the top, and tables have space above and below them.
- Headings have more space above than below, so each goes with its section, and their sizes step
  down more clearly, all smaller than the page title. First- and second-level headings are
  underlined, as on GitHub, and a heading's `#` link only shows when the heading is pointed at,
  or on touch screens.
- Quotes are a gray bar beside slightly muted text, as on GitHub, instead of a shaded box with a
  colored bar and a shadow, so they don't look like alerts, and have no empty space inside them.

### Removed

- The image is no longer also published as `merlinz01/gnotus-backend`, whose last version is 0.3.0.
  If your `compose.yml` uses it, follow [Upgrading older deployments](docs/upgrading.md#upgrading-older-deployments).

### Fixed

- Table columns aligned with `:-:` or `-:` are centered or right-aligned, and other columns are
  left-aligned. Before, the alignment was dropped, and all but the first column were centered.
  Tables in documents saved before show the alignment once the document is saved again.
- List items that start with a code block, quote or table show it as a block, lined up with
  the bullet. Before, it was squeezed onto the bullet's line, and quotes came apart.
- Nested lists follow on from their item without a gap above and below them.
- Inline code has no space around it outside its background, so punctuation right after it
  doesn't look detached, and code in a link has the link's color.
- If uploading a new site icon fails, the old icon is kept. Before, it was deleted first,
  so the default icon came back.
- Uploads are accepted when the browser sends a content type with parameters, like
  `text/plain; charset=utf-8`, another common name for the type, like `image/x-icon`,
  or `application/octet-stream` for a type it doesn't know. Uploads and the site icon are saved
  with the type of their extension, rather than the type the browser sent.
- `gnotus create-user` checks the username and password like the API does: the username must be
  3–50 characters long and not taken, and the password at least 8 characters long.

### Security

- Deactivating or deleting a user now logs them out. Before, they stayed logged in
  until their login expired, which is 7 days by default.
- Changing a user's password logs them out everywhere else, as does deactivating them,
  so reactivating a user doesn't bring back their old logins.
  A user who changes their own password stays logged in where they changed it.
- Searches only use the first 10 words of the query. Before, a search with many words
  could keep the server busy for a long time, and anyone could send one.
- Uploads are only shown in the browser if they're images, video, audio, PDFs or plain text;
  other files are always downloaded, and served without their type. Uploads with an extension
  whose type isn't known are saved as `application/octet-stream`, rather than with the type the
  browser sent. Before, if other extensions were allowed, an editor could upload a file
  that ran as a page or script of the site.
- At most 4 passwords are checked or hashed at once, since each takes 64 MiB of memory.
  Before, many logins at once could use up the server's memory.
- With `GNOTUS_CORS_ORIGINS` set to `["*"]`, other sites can only call the API anonymously.
  Before, any site the user visited could read the pages and API as them, if the browser
  sent the login cookie, as it does for other subdomains of the same domain.
  Sites listed by name can still call it as the logged-in user.
- API requests with a JSON body must send it with `Content-Type: application/json`.
  Before, another site's form could log a visitor in as someone else.
- API requests with a JSON body are limited to 64 KB, except saving and previewing documents,
  which are still limited to 32 MB. Before, anyone could send 32 MB to log in or search,
  which the server read into memory.
- Share link tokens are left out of the logs, so anyone who can read the logs can't use them.
- The CSRF cookie is only sent over HTTPS when `GNOTUS_SESSION_HTTPS_ONLY` is on, as the login cookie is.
- Requests must be sent within 30 seconds and answered within a minute, except uploads and
  downloads of files, which have 10 minutes. Before, a client that sent a request very slowly
  could keep its connection open for as long as it liked.
- Pages viewed while logged in are only cached by the browser until it's closed.
  Before, they were kept for up to a day, even after closing the browser without logging out,
  so private documents could be left on a shared computer.

## [0.3.0] - 2026-12-19

This release hardens the Docker image and changes `compose.yml` to match.
To upgrade, make sure `SECRET_KEY` in `.env` is at least 16 characters long,
then run these commands in your deployment's directory:

```bash
docker compose down
curl -L https://raw.githubusercontent.com/merlinz01/gnotus/main/compose.yml -o compose.yml
docker compose up -d
```

If you added settings to the `gnotus` service's `environment` in `compose.yml`,
like `GNOTUS_FRAME_ANCESTORS`, add them to the new one before starting it.
To keep your own `compose.yml` instead, change its image tag to `0.3`
and make the changes to it described below.

### Added

- `gnotus backup` copies the database, even while the server is running.
  See [Backups](docs/backups.md).
- A health check: the server answers `/_health` if it can read the database, and
  `compose.yml` checks it with the new `gnotus healthcheck` command, so `docker compose ps`
  shows whether Gnotus is healthy.

### Security

- The server refuses to start if `GNOTUS_SESSION_SECRET_KEY` or `GNOTUS_CSRF_SECRET_KEY`
  is set to fewer than 16 characters. An empty key, as given by `compose.yml` when `SECRET_KEY`
  was missing from `.env`, let anyone forge a login. `compose.yml` now refuses to start
  without `SECRET_KEY`; download the new one, or change `${SECRET_KEY}` in yours
  to `${SECRET_KEY:?Set SECRET_KEY in .env}`.
- The client address for rate limiting and logging is taken from the last address in the
  `X-Forwarded-For` header, the one the reverse proxy added, not the first, which the client
  could set to get around rate limiting. The header is now ignored unless
  `GNOTUS_TRUST_PROXY_HEADERS=true`, which the new `compose.yml` sets. If you run Gnotus behind
  a reverse proxy, add that setting to the `gnotus` service's `environment` in your `compose.yml`,
  or all requests will be rate limited together as coming from the proxy.
- The server no longer runs as root in the Docker image. It starts as root, gives the `nonroot`
  user (uid 65532) the database, the database's directory and the uploads, then switches to it,
  so existing data keeps working; commands run with `docker compose exec` switch too.
  The image sets the user with the new `GNOTUS_RUN_AS_USER` setting; set it to empty to keep
  running as root, and remove the `cap_drop` from `compose.yml`.
  The files in `data` other than Caddy's are then owned by uid 65532 on the host.
  `compose.yml` also makes the container's filesystem read-only apart from `/data` and `/tmp`,
  drops the capabilities the server doesn't need, and stops it gaining privileges.
- Other sites are sent only the site's origin as the referrer, not the page's path,
  and pages opened from other sites can't reach Gnotus's window. The `X-XSS-Protection` header
  turns off old browsers' XSS filters, and the HSTS header no longer asks for preloading,
  which browsers' preload lists don't accept without `includeSubDomains`.
- The Docker image is based on the distroless static image in place of Alpine, so it has
  no shell or system packages, which had vulnerabilities to patch. Commands like
  `docker compose exec gnotus gnotus create-user` still work, but there is no `sh` to run.
- Published images come with build provenance and an SBOM listing their contents,
  which `docker buildx imagetools inspect` shows.

## [0.2.0] - 2026-12-19

### Changed

- Search uses an index in the database in place of Meilisearch. Documents are indexed in the
  same transaction that changes them, so the index no longer needs rebuilding after setup,
  upgrades or restoring a backup. Searches still allow typos in longer words.
  The `GNOTUS_MEILISEARCH_*` settings are ignored, with a warning.
  To upgrade, change the image tag in `compose.yml` to `0.2`. To clean up, also remove the
  `search` service and the `GNOTUS_MEILISEARCH_*` settings from `compose.yml`,
  and delete `data/meilisearch`.

## [0.1.0] - 2026-12-19

The first versioned release.

### Changed

- Gnotus was rewritten in Go. It takes over the database of the Python version,
  from any release, and logged-in users stay logged in.
  The last Python image is `merlinz01/gnotus:python`.
- Docker images are now tagged with their version (`0.1.0`, `0.1` and `0`).
  `latest` is the latest release, and `edge` is the latest build of the main branch.
- `compose.yml` uses the `0.1` tag, so `docker compose pull` gets fixes but not the next minor version.

### Added

- The server backs up the database before applying migrations to it,
  to a file like `data/gnotus.db.backup-20260102-150405`.
- `gnotus version` prints the version, which the server also logs when it starts.

[Unreleased]: https://github.com/merlinz01/gnotus/compare/v0.4.0...HEAD
[0.4.0]: https://github.com/merlinz01/gnotus/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/merlinz01/gnotus/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/merlinz01/gnotus/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/merlinz01/gnotus/releases/tag/v0.1.0
