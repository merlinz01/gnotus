FROM golang:1.26.12@sha256:32e4116251cf38ec753a68834050bf4c973d3fd6678ffc02a0d932d1bcd4b0f3 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY embed.go icon.svg ./
COPY app/static ./app/static
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /gnotus ./cmd/gnotus

FROM alpine:3.22@sha256:49340b346798875b5592e5d420241f2f9cfba5f47e62ebb1446a1b34734e898f
COPY --from=build /gnotus /usr/local/bin/gnotus
ENV GNOTUS_LISTEN_ADDR=:8080
EXPOSE 8080
# The server applies any pending database migrations on startup
ENTRYPOINT ["gnotus"]
CMD ["serve"]
