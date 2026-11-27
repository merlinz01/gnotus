#!/usr/bin/bash
set -e
# Activate the virtual environment
source /venv/.venv/bin/activate
# Run the database migrations
aerich upgrade
# Run the FastAPI application with Uvicorn.
# Use a single worker: the rate limit counts and document trees are kept in memory.
uvicorn \
    --host 0.0.0.0 \
    --port 8080 \
    --workers 1 \
    --access-log \
    --proxy-headers \
    --forwarded-allow-ips "172.18.0.0/16" \
    app.main:app
