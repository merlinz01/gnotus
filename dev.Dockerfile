FROM golang:1.26.12@sha256:32e4116251cf38ec753a68834050bf4c973d3fd6678ffc02a0d932d1bcd4b0f3
WORKDIR /app
# The project directory is mounted by compose.dev.yml, and the module cache
# is kept in a volume
EXPOSE 8000
CMD ["go", "run", "./cmd/gnotus", "serve"]
