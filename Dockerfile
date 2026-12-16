# syntax=docker/dockerfile:1

ARG FFMPEG_VERSION=8.1.3-2
ARG FILY_BUILD_COMMIT=docker

# Stage 1: Fetch upstream Jellyfin FFmpeg portable binaries with pinned SHA-256.
FROM debian:12-slim AS ffmpeg
ARG TARGETARCH
ARG FFMPEG_VERSION
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl xz-utils \
    && rm -rf /var/lib/apt/lists/*
RUN set -eu; \
    case "${TARGETARCH}" in \
      amd64) \
        archive="jellyfin-ffmpeg_${FFMPEG_VERSION}_portable_linux64-gpl.tar.xz"; \
        sha256="1df84d04c4322902dba81c290508cdf3d89524d210b9fe03154bea6c4e3bfbb6" ;; \
      arm64) \
        archive="jellyfin-ffmpeg_${FFMPEG_VERSION}_portable_linuxarm64-gpl.tar.xz"; \
        sha256="6522585818059cc886363fb1dee86ac9b8579fec3b914337fb92974ef9eb9884" ;; \
      *) echo "Unsupported TARGETARCH: ${TARGETARCH}" >&2; exit 1 ;; \
    esac; \
    curl -fsSL --retry 3 -o "/tmp/${archive}" \
      "https://github.com/jellyfin/jellyfin-ffmpeg/releases/download/v${FFMPEG_VERSION}/${archive}"; \
    echo "${sha256}  /tmp/${archive}" | sha256sum --check --strict; \
    mkdir -p /tmp/ffmpeg /ffmpeg-out/bin; \
    tar -xJf "/tmp/${archive}" -C /tmp/ffmpeg; \
    for tool in ffmpeg ffprobe; do \
      found="$(find /tmp/ffmpeg -maxdepth 3 -type f -name "${tool}" | head -n 1)"; \
      cp "${found}" "/ffmpeg-out/bin/${tool}"; \
      chmod 0755 "/ffmpeg-out/bin/${tool}"; \
    done; \
    rm -rf "/tmp/${archive}" /tmp/ffmpeg

# Stage 2: Export static web workspace for local `docker build .`.
FROM node:22-bookworm-slim AS web-builder
ARG FILY_BUILD_COMMIT
ARG FILY_BUILD_VERSION=""
WORKDIR /src/web
COPY pkg/pkg.go /src/pkg/pkg.go
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN set -eu; \
    version="${FILY_BUILD_VERSION}"; \
    if [ -z "${version}" ]; then \
      version="$(sed -nE 's/^const Version = "([0-9]+\.[0-9]+\.[0-9]+)"$/\1/p' /src/pkg/pkg.go)"; \
    fi; \
    FILY_STATIC_EXPORT=1 FILY_BUILD_COMMIT="${FILY_BUILD_COMMIT}" FILY_BUILD_VERSION="${version}" npm run build

# Stage 3: Build Go + OpenCV + libvips + libheif on an Ubuntu 22.04 baseline.
FROM golang:1.23-bullseye AS go-toolchain

FROM ubuntu:22.04 AS native-builder
ARG FILY_BUILD_COMMIT
ARG FILY_DEV_RUN=""
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends \
      build-essential ca-certificates cmake curl meson ninja-build patchelf pkg-config python3 xz-utils \
      libaom-dev libexif-dev libexpat1-dev libglib2.0-dev libjpeg-dev liblcms2-dev \
      libpng-dev librsvg2-dev libtiff-dev libwebp-dev zlib1g-dev \
    && rm -rf /var/lib/apt/lists/*
COPY --from=go-toolchain /usr/local/go /usr/local/go
ENV PATH="/usr/local/go/bin:${PATH}"
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web-builder /src/web/out /tmp/web-dist
RUN FILY_BUILD_COMMIT="${FILY_BUILD_COMMIT}" FILY_DEV_RUN="${FILY_DEV_RUN}" \
      python3 packaging/desktop/build.py linux --dist /tmp/web-dist \
    && mkdir -p /out/fily \
    && tar -xzf build/Fily-*-Linux-*.tar.gz --strip-components=1 -C /out/fily

# Stage 4: Minimal runtime base shared by both source builds and CI release builds.
FROM debian:12-slim AS runtime-base
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates tzdata \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /opt/fily
COPY --from=ffmpeg /ffmpeg-out/bin/ /opt/fily/media/bin/
EXPOSE 8000
VOLUME ["/data"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD bash -c 'exec 3<>/dev/tcp/127.0.0.1/8000 && printf "GET /api/auth/status HTTP/1.0\r\nHost: localhost\r\n\r\n" >&3 && grep -q "200 OK" <&3'
ENTRYPOINT ["/opt/fily/fily"]
CMD ["--path", "/data", "--listen", "0.0.0.0:8000"]

# Fast target for CI: package a prebuilt Fily-Linux-*.tar.gz from the build context.
FROM runtime-base AS release
ARG ARCHIVE=Fily-Linux-x64.tar.gz
COPY ${ARCHIVE} /tmp/fily.tar.gz
RUN tar -xzf /tmp/fily.tar.gz --strip-components=1 -C /opt/fily \
    && rm -f /tmp/fily.tar.gz \
    && /opt/fily/fily --version \
    && /opt/fily/vips --version \
    && /opt/fily/media/bin/ffmpeg -version | head -n 1

# Default target for local `docker build .` and `docker compose up --build`.
FROM runtime-base AS final
COPY --from=native-builder /out/fily/ /opt/fily/
RUN /opt/fily/fily --version \
    && /opt/fily/vips --version \
    && /opt/fily/media/bin/ffmpeg -version | head -n 1
