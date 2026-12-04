# Build on the native platform and cross-compile, so arm64 images need no
# emulation. Both base images are pinned by multi-arch index digest.
FROM --platform=$BUILDPLATFORM golang:1.27.4@sha256:6c84d962396dfb090cedb41e7ec9e9f979888641bb159a317a2bcb11c4f99bd5 AS build
ARG TARGETOS TARGETARCH VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
# A static binary, so the runtime image needs no libc and no shell. /out/data
# becomes the only writable path.
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/updates ./cmd/updates \
    && mkdir /out/data

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /out/updates /updates
COPY --from=build --chown=65532:65532 /out/data /data
# SQLite temporary files must not land on the read-only root filesystem.
ENV TMPDIR=/data
USER 65532:65532
EXPOSE 8080 9090
ENTRYPOINT ["/updates"]
