
FROM debian:trixie-slim
COPY --from=ghcr.io/astral-sh/uv:latest /uv /usr/local/bin/uv
WORKDIR /venv
COPY ./pyproject.toml ./uv.lock ./
RUN uv sync --link-mode=copy --dev
WORKDIR /app
EXPOSE 8000
# Runs the tests of the Python version, until the Go rewrite replaces it.
# The project directory, including this script, is mounted when it runs.
CMD ["./entrypoint-dev.sh"]
