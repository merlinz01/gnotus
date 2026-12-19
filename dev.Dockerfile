FROM golang:1.27.5@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a
WORKDIR /app
# The project directory is mounted by compose.dev.yml, and the module cache
# is kept in a volume
EXPOSE 8000
CMD ["go", "run", "./cmd/gnotus", "serve"]
