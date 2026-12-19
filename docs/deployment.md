# Deploying Gnotus

The recommended way to run Gnotus is with Docker Compose 2.23 or later.
The provided `compose.yml` runs Gnotus behind [Caddy](https://caddyserver.com),
which gets an HTTPS certificate for your domain automatically.

1. **Download the Compose file** into an empty directory:

   ```bash
   curl -L https://raw.githubusercontent.com/merlinz01/gnotus/main/compose.yml -o compose.yml
   ```

1. **Create a `.env` file** next to it:

   ```ini
   # The domain Caddy serves Gnotus on, and gets a certificate for.
   # Leave it out to serve http://localhost.
   CADDY_DOMAIN=my.domain.com
   # The email address for Let's Encrypt, which issues the certificate
   CADDY_EMAIL=me@example.com
   # The site's URL, used in links to it
   GNOTUS_BASE_URL=https://my.domain.com
   # The key for signing logins: a long random string,
   # like the output of `openssl rand -base64 32`
   SECRET_KEY=your-secret-key
   ```

1. **Start Gnotus:**

   ```bash
   docker compose up -d
   ```

1. **Create the first admin user**, answering the prompts:

   ```bash
   docker compose exec gnotus gnotus create-user
   ```

You can now log in at your domain, or at `http://localhost`.
Everything Gnotus keeps is in the `data` directory next to `compose.yml`.

See [Configuration](configuration.md) for the settings you can change,
and [Backups](backups.md) for how to back up the `data` directory.

## Embedding documents in other sites

Add `?embed=1` to a document's URL to show just its content, without the header and sidebar.
To let other sites show these pages in an `<iframe>`, list them in `GNOTUS_FRAME_ANCESTORS`
as [CSP sources](https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/Content-Security-Policy/frame-ancestors):

```yaml
- GNOTUS_FRAME_ANCESTORS=["https://example.com", "https://*.example.com"]
```

Only the `?embed=1` versions of the document pages and the home page can be embedded.
Links in an embedded page open in the embedding page's window,
so if the `<iframe>` has a `sandbox` attribute, it needs
`allow-top-navigation-by-user-activation` for links to work.

## IPv6

If your server is reachable over IPv6, turn on IPv6 in Docker's network,
or Gnotus sees every IPv6 visitor as coming from Docker's gateway,
and rate limits them all together.

1. Turn on `ip6tables` in Docker's configuration, usually `/etc/docker/daemon.json`,
   and restart Docker with `sudo systemctl restart docker`:

   ```json
   {
     "ip6tables": true
   }
   ```

1. Create a `compose.override.yml` next to `compose.yml`, with an IPv6 subnet of your own:

   ```yaml
   networks:
     default:
       enable_ipv6: true
       ipam:
         config:
           - subnet: 2001:db8:1::/64
   ```

1. Restart Gnotus with `docker compose down` and `docker compose up -d`.
