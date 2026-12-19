# Configuration

Gnotus reads its settings from environment variables.
To change one, add it to the `environment` section of the `gnotus` service in `compose.yml`.
Lists are given in JSON, like `["png", "pdf"]`.

| Setting                                     | Default                     | Description                                                                                                                                                                             |
| ------------------------------------------- | --------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GNOTUS_BASE_URL`                           | `http://localhost`          | The site's URL, used in links to it, like in the sitemap                                                                                                                                |
| `GNOTUS_DB_URL`                             | `sqlite://./gnotus.db`      | The database file, as `sqlite:` and its path                                                                                                                                            |
| `GNOTUS_UPLOADS_DIR`                        | `./uploads`                 | The directory uploaded files are kept in                                                                                                                                                |
| `GNOTUS_LISTEN_ADDR`                        | `:8080`                     | The address the server listens on                                                                                                                                                       |
| `GNOTUS_LOG_LEVEL`                          | `INFO`                      | `CRITICAL`, `ERROR`, `WARNING`, `INFO` or `DEBUG`                                                                                                                                       |
| `GNOTUS_TRUST_PROXY_HEADERS`                | `false`                     | Take the client's address from the `X-Forwarded-For` header set by a reverse proxy, for logging and rate limiting. Only turn this on behind a proxy that sets it, as `compose.yml` does |
| `GNOTUS_SESSION_SECRET_KEY`                 | random                      | The key for signing logins, at least 16 characters. With a random key, users are logged out when the server restarts                                                                    |
| `GNOTUS_CSRF_SECRET_KEY`                    | random                      | The key for signing CSRF tokens, at least 16 characters                                                                                                                                 |
| `GNOTUS_SESSION_MAX_AGE`                    | `604800`                    | How long a login lasts, in seconds (7 days)                                                                                                                                             |
| `GNOTUS_SESSION_COOKIE`                     | `__Secure-session`          | The name of the login cookie                                                                                                                                                            |
| `GNOTUS_SESSION_HTTPS_ONLY`                 | `true`                      | Only send the login and CSRF cookies over HTTPS                                                                                                                                         |
| `GNOTUS_SESSION_SAME_SITE`                  | `strict`                    | The login cookie's `SameSite`: `strict`, `lax` or `none`                                                                                                                                |
| `GNOTUS_CSRF_COOKIE_SAMESITE`               | `strict`                    | The CSRF cookie's `SameSite`: `strict`, `lax` or `none`                                                                                                                                 |
| `GNOTUS_CSRF_COOKIE_DOMAIN`                 |                             | The CSRF cookie's `Domain`, if it should be sent to subdomains                                                                                                                          |
| `GNOTUS_CORS_ORIGINS`                       | `[]`                        | Other sites allowed to call the API from browsers as the logged-in user, like `["https://example.com"]`. With `"*"`, any site can call it, but only anonymously                         |
| `GNOTUS_FRAME_ANCESTORS`                    | `[]`                        | Other sites allowed to embed documents (see [Embedding](deployment.md#embedding-documents-in-other-sites))                                                                                           |
| `GNOTUS_RATE_LIMIT_REQUESTS`                | `60`                        | How many requests that change data a client can make in the window, or `0` for no limit                                                                                                 |
| `GNOTUS_RATE_LIMIT_WINDOW`                  | `60`                        | The rate limit's window, in seconds                                                                                                                                                     |
| `GNOTUS_MAX_UPLOAD_SIZE`                    | `10485760`                  | The largest upload, in bytes (10 MB)                                                                                                                                                    |
| `GNOTUS_MAX_UPLOAD_FILENAME_LENGTH`         | `64`                        | The longest uploaded file name                                                                                                                                                          |
| `GNOTUS_ALLOWED_UPLOAD_FILENAME_EXTENSIONS` | images, `mp4`, `pdf`, `txt` | The file extensions that can be uploaded                                                                                                                                                |
| `GNOTUS_MAX_ICON_SIZE`                      | `524288`                    | The largest site icon, in bytes (512 KB)                                                                                                                                                |
| `GNOTUS_ALLOWED_ICON_EXTENSIONS`            | `svg` and images            | The file extensions a site icon can have                                                                                                                                                |
| `GNOTUS_DISABLE_SEARCH`                     | `false`                     | Turn off search                                                                                                                                                                         |
| `GNOTUS_OIDC_ISSUER`                        |                             | The URL of the OpenID Connect provider, which turns on [single sign-on](#single-sign-on)                                                                                                |
| `GNOTUS_OIDC_CLIENT_ID`                     |                             | The client ID Gnotus has at the provider                                                                                                                                                |
| `GNOTUS_OIDC_CLIENT_SECRET`                 |                             | The client secret, unless the provider has Gnotus as a public client                                                                                                                    |
| `GNOTUS_OIDC_NAME`                          | `SSO`                       | The provider's name on the login button, like "Log in with SSO"                                                                                                                         |
| `GNOTUS_OIDC_USERNAME_CLAIM`                | `preferred_username`        | The claim of the ID token that has the username to log in as; with `email`, the address must be verified                                                                                |
| `GNOTUS_RUN_AS_USER`                        |                             | When started as root, give this user the database and uploads, then switch to it. The Docker image sets it to `nonroot`                                                                 |

`compose.yml` sets the database and uploads paths under `/data`, `GNOTUS_TRUST_PROXY_HEADERS`,
and both secret keys to `SECRET_KEY`.
Settings can also be given in a `.env` file in the server's working directory,
or as files named after them in the directories listed in `GNOTUS_SECRETS_DIR`,
like [Docker secrets](https://docs.docker.com/compose/how-tos/use-secrets/) in `/run/secrets`.
Environment variables take precedence over the `.env` file, which takes precedence over the secrets.

## Single sign-on

Users can log in with an [OpenID Connect](https://openid.net/developers/how-connect-works/) provider,
like Authentik, Keycloak, Microsoft Entra ID or Google, as well as with their password.

1. At the provider, add Gnotus as an application, with `https://<your site>/_oidc/callback` as its redirect URI.
   `GNOTUS_BASE_URL` must be the site's URL for this to match.
2. Set `GNOTUS_OIDC_ISSUER`, `GNOTUS_OIDC_CLIENT_ID` and `GNOTUS_OIDC_CLIENT_SECRET`,
   and `GNOTUS_OIDC_NAME` to the name to show on the login button.
   The issuer URL must use HTTPS, except on `localhost`.
3. Create the users in Gnotus, with the usernames they have at the provider.

Single sign-on doesn't create accounts: the first time someone logs in with it,
Gnotus finds the user whose username is the value of the `GNOTUS_OIDC_USERNAME_CLAIM` claim,
and links them to the provider's account.
After that, they're found by the link, so either username can change.
Admins can still set a password for them, and deactivating or deleting them works as usual.

Because the first login is matched by username, choose a claim that people can't change themselves
at the provider, like the username in Authentik or Keycloak if users can't edit it.
With `email`, Gnotus only uses addresses that the provider says are verified.
