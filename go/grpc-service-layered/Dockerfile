# Go toolchain version.
ARG GO_VERSION=1.27.5

# Main package to build and the path the compiled binary is written to.
ARG MAIN_PKG=./cmd/service
ARG BIN_PATH=/bin/service

# Build metadata injected into the metadata package.
# There is no .git directory in the build context, so these are passed in as build arguments.
ARG VERSION=dev
ARG COMMIT=unknown
ARG BRANCH=unknown
ARG BUILD_TIME=unknown


################################################## BUILD STAGE ##################################################

# BUILDPLATFORM is the platform of the build machine and is set automatically by the builder.
# Without it, cross-platform builds would run the Go compiler under slow emulation.
# With it, the compiler always runs natively and cross-compiles for the target platform.
FROM --platform=${BUILDPLATFORM} golang:${GO_VERSION}-alpine AS build

WORKDIR /src

# Download the modules in a separate layer,
# so they are only downloaded again when go.mod or go.sum changes.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# Cross-compilation: the builder sets TARGETOS and TARGETARCH from the --platform flag.
# If the flag is omitted, the image is built for the platform of the build machine.
#
#   One platform:       podman build --platform linux/amd64 -t <image> .
#   Multiple platforms: podman build --platform linux/amd64,linux/arm64 --manifest <image> .
#
ARG TARGETOS TARGETARCH

# Bring the global build arguments into this stage.
# Declared after the module download because changing them invalidates the cache of later layers.
ARG MAIN_PKG BIN_PATH VERSION COMMIT BRANCH BUILD_TIME

# Keep the Go build cache in a cache mount, so only the changed packages are recompiled.
#
# CGO_ENABLED=0 builds a pure Go binary that does not use any C code.
# Go can then cross-compile on its own, without a C compiler for the target platform.
# The binary is also statically linked, so it can run on the distroless static image, which has no C library.
RUN --mount=type=cache,target=/root/.cache/go-build \
    METADATA_PKG="$(go list ./metadata)" && \
    CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" \
    go build \
      -trimpath \
      -buildvcs=false \
      -ldflags " \
        -s -w \
        -X '${METADATA_PKG}.Version=${VERSION}' \
        -X '${METADATA_PKG}.Commit=${COMMIT}' \
        -X '${METADATA_PKG}.Branch=${BRANCH}' \
        -X '${METADATA_PKG}.GoVersion=$(go env GOVERSION | sed 's/^go//')' \
        -X '${METADATA_PKG}.BuildTool=Dockerfile' \
        -X '${METADATA_PKG}.BuildTime=${BUILD_TIME}' \
      " \
      -o "${BIN_PATH}" \
      "${MAIN_PKG}"


################################################## FINAL STAGE ##################################################

# The nonroot tag sets the default user to nonroot (65532:65532).
FROM gcr.io/distroless/static-debian13:nonroot

# Bring the global build arguments into this stage.
ARG BIN_PATH VERSION COMMIT BUILD_TIME

# https://github.com/opencontainers/image-spec/blob/main/annotations.md
LABEL org.opencontainers.image.title="grpc-service-layered"
LABEL org.opencontainers.image.version="${VERSION}"
LABEL org.opencontainers.image.revision="${COMMIT}"
LABEL org.opencontainers.image.created="${BUILD_TIME}"

# The binary is owned by root and is read-only,
# so the nonroot user can run it but cannot modify it.
COPY \
  --from=build \
  --chown=root:root \
  --chmod=0555 \
  "${BIN_PATH}" /usr/local/bin/service

# Run as the distroless non-root user (nonroot:nonroot).
# Using numeric IDs lets Kubernetes verify runAsNonRoot without resolving user names.
USER 65532:65532

# 8080: gRPC service
# 9090: system HTTP server
EXPOSE 8080 9090

# Use the exec form so the binary runs as PID 1
# and receives SIGTERM directly for graceful shutdown.
ENTRYPOINT ["/usr/local/bin/service"]
