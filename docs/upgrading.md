# Upgrading Gnotus

Within a minor version, like 0.3, upgrade with:

```bash
docker compose pull
docker compose up -d
```

A new minor version may need changes to your deployment, so `compose.yml` only follows the minor version
it names in its image tag. To move to a new one, follow the steps in its section of the [changelog](../CHANGELOG.md),
which is also on the [releases](https://github.com/merlinz01/gnotus/releases) page.
Run `docker compose exec gnotus gnotus version` to see which version you are running.

The server applies any pending database migrations when it starts.
Before it changes the database, it copies it to a file like `data/gnotus.db.backup-20260102-150405`
(the time is in UTC), which is kept until you delete it.
To go back to the previous version, [restore](backups.md#restoring-a-backup) that copy and start the previous version.

## Versions

Gnotus follows [Semantic Versioning](https://semver.org).
The `merlinz01/gnotus` image has these tags:

- `0.3.0`: exactly that version.
- `0.3`: the latest release of that minor version, which `compose.yml` uses.
- `0`: the latest release of that major version.
- `latest`: the latest release.
- `edge`: the latest build of the main branch, which may not be ready for use.

## Upgrading older deployments

Deployments from before versioned releases use the `merlinz01/gnotus-backend` image,
which is no longer published (its last version is 0.3.0), and an older `compose.yml`.
To upgrade, make sure `SECRET_KEY` in `.env` is at least 16 characters long,
and replace `compose.yml` with the current one:

```bash
docker compose down
curl -L https://raw.githubusercontent.com/merlinz01/gnotus/main/compose.yml -o compose.yml
docker compose up -d
```

If the old `compose.yml` had a `search` service, also delete `data/meilisearch`,
as search no longer uses Meilisearch.

Gnotus was rewritten in Go in 0.1.0. The Go version takes over the database of the Python version,
from any release, and logged-in users stay logged in.
The Python version can't be run on the database afterwards, only on the backup made before the upgrade.
To go back to it, restore that backup and set the `gnotus` service's image in `compose.yml`
to `docker.io/merlinz01/gnotus:python`, the last Python release.
