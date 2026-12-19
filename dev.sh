#!/bin/sh
# Runs a gnotus command with development settings, by default the server.
# Settings already in the environment take precedence over these.
set -e
cd "$(dirname "$0")"

: "${GNOTUS_BASE_URL:=http://localhost:5173}"
: "${GNOTUS_LISTEN_ADDR:=127.0.0.1:5173}"
: "${GNOTUS_DB_URL:=sqlite:./data/gnotus.db}"
: "${GNOTUS_UPLOADS_DIR:=./data/uploads}"
: "${GNOTUS_LOG_LEVEL:=DEBUG}"
# Serve the templates, styles and scripts from the project, reloading changes
: "${GNOTUS_DEV_DIR:=.}"
: "${GNOTUS_SESSION_COOKIE:=session}"
: "${GNOTUS_SESSION_SECRET_KEY:=dev_session_secret_key}"
: "${GNOTUS_SESSION_HTTPS_ONLY:=false}"
: "${GNOTUS_CSRF_SECRET_KEY:=dev_csrf_secret_key}"
export GNOTUS_BASE_URL GNOTUS_LISTEN_ADDR GNOTUS_DB_URL GNOTUS_UPLOADS_DIR GNOTUS_LOG_LEVEL \
	GNOTUS_DEV_DIR GNOTUS_SESSION_COOKIE GNOTUS_SESSION_SECRET_KEY GNOTUS_SESSION_HTTPS_ONLY \
	GNOTUS_CSRF_SECRET_KEY

mkdir -p data
if [ $# -eq 0 ]; then
	set -- serve
fi
exec go run ./cmd/gnotus "$@"
