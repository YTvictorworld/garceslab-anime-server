# syntax=docker/dockerfile:1
#
# Garceslab Anime: server image with the web interface embedded.
#
#   docker build -t garceslab-anime-server .
#
# Runs as the rootless user `seanime` (uid/gid 1000) with HOME=/home/seanime, so the
# data lives in /home/seanime/.config/Seanime, the same layout as the community
# rootless Seanime images. Mount a volume at /home/seanime to keep it.
#
# The runtime is Debian (glibc) so that NVIDIA's driver libraries, which the NVIDIA
# Container Toolkit mounts into the container when it is given the GPU, can load; its ffmpeg
# is jellyfin-ffmpeg, which can encode and decode on the GPU (NVENC/NVDEC, scale_cuda).
# Without a GPU the image works the same; see docs/development/dependencies.md.

ARG NODE_VERSION=22
ARG GO_VERSION=1.27.1
ARG DEBIAN_RELEASE=trixie

# jellyfin-ffmpeg, pinned by version and sha256 (one .deb per architecture, from
# https://github.com/jellyfin/jellyfin-ffmpeg/releases). 8.1.3-2's Debian packages are built
# against nv-codec-headers n12.0.16.1 (its docker-build.sh), so they ask the driver for NVENC
# API 12.0 (driver 520.56.06 or newer). Builds against 13.1 headers ask for 13.1 and fail on
# the mini PC's driver 595 (API 13.0) with "Required: 13.1 Found: 13.0": check the headers'
# version before changing this pin. The package must match DEBIAN_RELEASE.
ARG JELLYFIN_FFMPEG_VERSION=8.1.3-2
ARG JELLYFIN_FFMPEG_SHA256_AMD64=82bd7422530740af738891c54b548eadf9bb572ff875976eddbe231e6f02482b
ARG JELLYFIN_FFMPEG_SHA256_ARM64=21e7f67d3fe70b4c757f8c5064f1317e2580a08b3b84460b7a79af0a99c1095f

# Tesseract OCR (#100 step 15: image subtitles become text), Debian's packages, pinned to the
# versions in the release above. The language data are the three OCR languages of the plan:
# English, French and Spanish. A Debian point release that replaces a version needs the pin
# moved (the build fails clearly when the pinned one is gone). Most of the size is libicu (37 MB), which libtesseract
# needs; the orientation/script data (osd, 10 MB, pulled in by tesseract-ocr) is removed after the
# install: the OCR never asks for page orientation (--psm 6).
ARG TESSERACT_VERSION=5.5.0-1+b1
ARG TESSDATA_VERSION=1:4.1.0-2

###############################################################################
# 1. Web interface (seanime-web -> out/)
###############################################################################
FROM node:${NODE_VERSION}-alpine AS web
WORKDIR /src/seanime-web
COPY seanime-web/package.json seanime-web/package-lock.json ./
COPY seanime-web/patches ./patches
RUN npm ci --no-audit --no-fund
COPY seanime-web/ ./
RUN npm run build

###############################################################################
# 2. Server (Go, web embedded from web/)
###############################################################################
FROM golang:${GO_VERSION}-alpine AS server
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN rm -rf web && mkdir web
COPY --from=web /src/seanime-web/out/ ./web/
ENV CGO_ENABLED=0
RUN go build -trimpath -ldflags="-s -w" -tags=nosystray -o /out/seanime .

###############################################################################
# 3. jellyfin-ffmpeg package, downloaded and checked
###############################################################################
FROM debian:${DEBIAN_RELEASE}-slim AS ffmpeg
ARG TARGETARCH
ARG DEBIAN_RELEASE
ARG JELLYFIN_FFMPEG_VERSION
ARG JELLYFIN_FFMPEG_SHA256_AMD64
ARG JELLYFIN_FFMPEG_SHA256_ARM64
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl \
 && rm -rf /var/lib/apt/lists/*
RUN set -eu; \
    case "${TARGETARCH}" in \
      amd64) sha="${JELLYFIN_FFMPEG_SHA256_AMD64}" ;; \
      arm64) sha="${JELLYFIN_FFMPEG_SHA256_ARM64}" ;; \
      *) echo "no jellyfin-ffmpeg package for ${TARGETARCH}" >&2; exit 1 ;; \
    esac; \
    major="${JELLYFIN_FFMPEG_VERSION%%.*}"; \
    deb="jellyfin-ffmpeg${major}_${JELLYFIN_FFMPEG_VERSION}-${DEBIAN_RELEASE}_${TARGETARCH}.deb"; \
    curl -fsSL --retry 3 -o /jellyfin-ffmpeg.deb \
      "https://github.com/jellyfin/jellyfin-ffmpeg/releases/download/v${JELLYFIN_FFMPEG_VERSION}/${deb}"; \
    echo "${sha}  /jellyfin-ffmpeg.deb" | sha256sum -c -

###############################################################################
# 4. Runtime
###############################################################################
FROM debian:${DEBIAN_RELEASE}-slim

ARG VERSION=dev
ARG TESSERACT_VERSION
ARG TESSDATA_VERSION
ARG REVISION=unknown
ARG SOURCE=https://github.com/YTvictorworld/garceslab-anime-server

LABEL org.opencontainers.image.title="Garceslab Anime" \
      org.opencontainers.image.description="Based on Seanime (GPL-3.0), focused on LG webOS TVs. Not affiliated with Seanime." \
      org.opencontainers.image.licenses="GPL-3.0-only" \
      org.opencontainers.image.source="${SOURCE}" \
      org.opencontainers.image.url="${SOURCE}" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}"

# jellyfin-ffmpeg installs in /usr/lib/jellyfin-ffmpeg; the links put ffmpeg and ffprobe where
# the Alpine image had them, so the server's default ("ffmpeg"/"ffprobe" from PATH) and a path
# saved in the settings keep working.
RUN --mount=type=bind,from=ffmpeg,source=/jellyfin-ffmpeg.deb,target=/tmp/jellyfin-ffmpeg.deb \
    apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates tzdata curl /tmp/jellyfin-ffmpeg.deb \
      "tesseract-ocr=${TESSERACT_VERSION}" \
      "tesseract-ocr-eng=${TESSDATA_VERSION}" "tesseract-ocr-fra=${TESSDATA_VERSION}" "tesseract-ocr-spa=${TESSDATA_VERSION}" \
 && rm -rf /var/lib/apt/lists/* \
 && rm -f /usr/share/tesseract-ocr/5/tessdata/osd.traineddata \
 && ln -s /usr/lib/jellyfin-ffmpeg/ffmpeg /usr/bin/ffmpeg \
 && ln -s /usr/lib/jellyfin-ffmpeg/ffprobe /usr/bin/ffprobe \
 && groupadd --gid 1000 seanime \
 && useradd --uid 1000 --gid seanime --home-dir /home/seanime --create-home \
      --shell /usr/sbin/nologin seanime

COPY --from=server /out/seanime /app/seanime
COPY LICENSE NOTICE MODIFICATIONS.md /app/
COPY modifications /app/modifications

# What the NVIDIA Container Toolkit mounts when the container is given the GPU: video for
# NVENC/NVDEC, compute for CUDA (scale_cuda), utility for nvidia-smi. No GPU is given by default.
ENV HOME=/home/seanime \
    NVIDIA_DRIVER_CAPABILITIES=compute,video,utility
WORKDIR /app
USER 1000
EXPOSE 43211

HEALTHCHECK --interval=30s --timeout=10s --start-period=5s --retries=3 \
  CMD curl -fsS -o /dev/null http://localhost:43211 || exit 1

CMD ["/app/seanime"]
