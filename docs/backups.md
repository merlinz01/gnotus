# Backups

Gnotus keeps the database `gnotus.db` and the uploaded files in `uploads` in the `data` directory.
Don't copy `gnotus.db` while the server is running, as the copy may be inconsistent.
Instead, have the server make a copy of the database:

```bash
docker compose exec gnotus gnotus backup
```

This writes a file like `data/gnotus.db.backup-20260102-150405`.
Copy it and the `uploads` directory to somewhere safe, like another machine,
and then delete it from `data`.
Uploaded files are never changed once written, so the `uploads` directory can be copied at any time.

## Restoring a backup

1. Stop Gnotus with `docker compose down`.
1. Replace `data/gnotus.db` with the backup.
1. Delete `data/gnotus.db-wal` and `data/gnotus.db-shm` if they exist,
   as they belong to the database you replaced.
1. Copy back the `uploads` directory, if you're restoring it too.
1. Start Gnotus with `docker compose up -d`.

The files in `data` are owned by the user Gnotus runs as (uid 65532), so you may need `sudo` to change them.
