
FROM debian:trixie-slim@sha256:353279db7fe205451ab3aaf24621c31ce51c344b72fc8a1e9e8003dc03833747
COPY --from=ghcr.io/astral-sh/uv:0.14.0@sha256:63f073253f2826c7776cfd6072c08003422c4ada0ed87c7edc734ad2358f2c7f /uv /usr/local/bin/uv
WORKDIR /venv
COPY ./pyproject.toml ./uv.lock ./
RUN uv sync --link-mode=copy --dev
WORKDIR /app
EXPOSE 8000
# Runs the tests of the Python version, until the Go rewrite replaces it.
# The project directory, including this script, is mounted when it runs.
CMD ["./entrypoint-dev.sh"]
