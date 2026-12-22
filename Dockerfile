# daily-digest for linux/amd64 and linux/arm64. The digest of an image is what
# is used; the tag beside it says which one that is.

# Go compiles for the other architecture itself, so nothing runs emulated.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY go.mod main.go ./
COPY internal internal
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /daily-digest .

# No shell and no package manager; runs as uid 65532.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
# Links the GHCR package to this repository.
LABEL org.opencontainers.image.source=https://github.com/d0u9/daily-digest
COPY --from=build /daily-digest /app/daily-digest
COPY assets /app/assets
# The assets belong to the image, so the configuration need not name them.
ENTRYPOINT ["/app/daily-digest", "-assets", "/app/assets"]
CMD ["-config", "/etc/daily-digest/config.json"]
