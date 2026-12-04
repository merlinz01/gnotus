FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY embed.go icon.svg ./
COPY app/static ./app/static
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /gnotus ./cmd/gnotus

FROM alpine:3.22
COPY --from=build /gnotus /usr/local/bin/gnotus
ENV GNOTUS_LISTEN_ADDR=:8080
EXPOSE 8080
# The server applies any pending database migrations on startup
ENTRYPOINT ["gnotus"]
CMD ["serve"]
