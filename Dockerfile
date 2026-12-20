# syntax=docker/dockerfile:1.29.0@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183

# CI builds each arch on a native runner. The build stage still runs on
# $BUILDPLATFORM and cross-compiles, so a local `buildx --platform
# linux/amd64,linux/arm64` only emulates the runtime stage's `apk add`.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
# Modules first, so source edits don't re-download them. All pure Go
# (zebrash and its barcode/font deps), so CGO stays off and the cross-compile
# needs no target toolchain.
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY web ./web
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/labelprint .

FROM alpine:3.25.1@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e

LABEL org.opencontainers.image.title="labelprint" \
      org.opencontainers.image.description="Upload ZPL, PDF, PNG, JPEG or GIF files and print them on a label printer via LPrint" \
      org.opencontainers.image.source="https://github.com/owine/labelprint" \
      org.opencontainers.image.vendor="owine" \
      org.opencontainers.image.licenses="MIT"

# Package versions are pinned to the base image's Alpine release line; Renovate
# extracts these pins natively (datasource `apk`) against the registryUrls
# branch in .github/renovate.json.
# - poppler-utils: pdfinfo + pdftoppm, which render PDFs to PNG
# - font-liberation: metric-compatible stand-ins for Helvetica/Times/Courier.
#   Carrier label PDFs often reference those fonts without embedding them;
#   with no fonts installed poppler would draw that text as nothing.
# - fontconfig: how poppler finds those stand-ins
# - busybox, busybox-binsh, ssl_client: temporary pull-forward pins for
#   CVE-2026-124747 (alpine:3.25.1 ships 1.38.0-r9; fixed in r12). Remove them
#   once the base image ships r12 or later; the apk-pin-satisfied issue flags
#   them when the base reaches the pinned version.
#
# APK_CLOSURE is a cache key, not a setting: CI passes a hash of the package
# set this `apk add` resolves to today, so the layer rebuilds when a
# transitive package gets a new build. Empty for local builds.
ARG APK_CLOSURE=
RUN apk add --no-cache \
    poppler-utils=25.12.0-r1 \
    font-liberation=2.1.5-r2 \
    fontconfig=2.18.4-r0 \
    busybox=1.38.0-r13 \
    busybox-binsh=1.38.0-r13 \
    ssl_client=1.38.0-r13 && \
    # Build the font cache now: the root filesystem is read-only at runtime.
    fc-cache -f && \
    pdftoppm -v

COPY --from=build /out/labelprint /usr/local/bin/labelprint

# Unprivileged, and HOME on the tmpfs so nothing tries to write elsewhere.
USER 65532:65532
ENV HOME=/tmp
# Go's heap limit, under the 512 MB container in deploy/compose.yaml: two
# image decodes at their 96 MB estimate, the uploads and the tmpfs PDFs all
# count against it. Raise it together with mem_limit.
ENV GOMEMLIMIT=400MiB
EXPOSE 8080

# Checks only that this process serves HTTP; LPrint being down is a printer
# problem, not a reason for Docker to restart the container.
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/usr/local/bin/labelprint", "healthcheck"]

ENTRYPOINT ["/usr/local/bin/labelprint"]
