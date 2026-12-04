FROM golang:1.26
WORKDIR /app
# The project directory is mounted by compose.dev.yml, and the module cache
# is kept in a volume
EXPOSE 8000
CMD ["go", "run", "./cmd/gnotus", "serve"]
