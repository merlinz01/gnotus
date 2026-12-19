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

FROM gcr.io/distroless/static-debian13@sha256:4c2cd1dee442c9a99924a378c7c126fac8fef14771579ef567c3f2bdd7a5122a
ENV GNOTUS_RUN_AS_USER=nonroot
COPY --from=build /gnotus /usr/local/bin/gnotus
ENV GNOTUS_LISTEN_ADDR=:8080
EXPOSE 8080
ENTRYPOINT ["gnotus"]
CMD ["serve"]
