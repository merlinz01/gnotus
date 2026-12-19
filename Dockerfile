FROM golang:1.27.5@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY embed.go icon.svg ./
COPY static ./static
COPY cmd ./cmd
COPY internal ./internal
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /gnotus ./cmd/gnotus

FROM alpine:3.22@sha256:49340b346798875b5592e5d420241f2f9cfba5f47e62ebb1446a1b34734e898f
RUN addgroup -S -g 10001 gnotus && \
    adduser -S -D -H -u 10001 -G gnotus -s /sbin/nologin gnotus
ENV GNOTUS_RUN_AS_USER=gnotus
COPY --from=build /gnotus /usr/local/bin/gnotus
ENV GNOTUS_LISTEN_ADDR=:8080
EXPOSE 8080
ENTRYPOINT ["gnotus"]
CMD ["serve"]
