# Management commands

The `gnotus` binary runs the server by default, and has these other commands,
which you can run in a deployment with `docker compose exec gnotus gnotus <command>`:

- `gnotus create-user` creates a user, prompting for the details not given as options.
- `gnotus sample-db` creates a new database with sample users, documents, revisions, uploads and a share link,
  for trying out or testing Gnotus. Everything in it, about a made-up company, is fictional.
  Set `GNOTUS_DB_URL` to a file that doesn't exist yet.
  The users' password is `password`, or the one given with `-password`.
- `gnotus backup` copies the database, even while the server is running (see [Backups](backups.md)).
- `gnotus dump -dir <dir>` (or `-zip <file>`, or `-single-file <file>`) exports the documents as Markdown files,
  optionally with `-revisions`, `-attachments`, or only the `-public` documents.
- `gnotus migrate` brings the database schema up to date, as the server also does when it starts.
- `gnotus index` rebuilds the search index.
- `gnotus healthcheck` checks that the server is up and can read the database,
  for the health check in `compose.yml`, whose status `docker compose ps` shows.
- `gnotus version` prints the version.

Run `gnotus <command> -h` for a command's options.
