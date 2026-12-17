# syntax=docker/dockerfile:1

ARG INCLUDE_MIHOMO=false
ARG APP_VERSION=

# Stage 1: Build static frontend on host platform (no QEMU needed)
FROM --platform=$BUILDPLATFORM node:22-alpine AS frontend-builder
ARG APP_VERSION=
WORKDIR /src/frontend
ENV COREPACK_ENABLE_DOWNLOAD_PROMPT=0
RUN corepack enable

COPY frontend/package.json frontend/pnpm-lock.yaml frontend/pnpm-workspace.yaml ./
RUN corepack install && pnpm install --frozen-lockfile

COPY VERSION /src/VERSION
COPY frontend/ ./
ENV VITE_APP_ENV=prod
ENV VITE_API_BASE_URL=/
RUN VER="${APP_VERSION:-$(tr -d '[:space:]' < /src/VERSION)}" && \
    VITE_APP_VERSION="${VER}" pnpm run build

# Stage 2: Cross-compile zero-CGO Go backend (+ optional mihomo) for target platform
FROM --platform=$BUILDPLATFORM golang:1.23-alpine AS backend-builder
ARG TARGETOS
ARG TARGETARCH
ARG INCLUDE_MIHOMO=false
ARG APP_VERSION=
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}

WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download

COPY VERSION /src/VERSION
COPY backend/ ./
RUN VER="${APP_VERSION:-$(tr -d '[:space:]' < /src/VERSION)}" && \
    mkdir -p /out/mihomo-opt && \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w -X backend/internal/config.Version=${VER}" -o /out/main .

RUN if [ "${INCLUDE_MIHOMO}" = "true" ]; then \
      apk add --no-cache curl gzip && \
      TAG=$(curl -fsSLI -o /dev/null -w '%{url_effective}' https://github.com/MetaCubeX/mihomo/releases/latest | awk -F/ '{print $NF}') && \
      ASSET_PATH=$(curl -fsSL "https://github.com/MetaCubeX/mihomo/releases/expanded_assets/${TAG}" \
        | grep -oE "/MetaCubeX/mihomo/releases/download/[^\"']+/mihomo-${TARGETOS}-${TARGETARCH}-[^\"']+\\.gz" \
        | grep -viE "alpha|go120|-v1-|-v2-|-v3-|compatible" \
        | head -n 1) && \
      if [ -z "${ASSET_PATH}" ]; then \
        ASSET_PATH=$(curl -fsSL "https://github.com/MetaCubeX/mihomo/releases/expanded_assets/${TAG}" \
          | grep -oE "/MetaCubeX/mihomo/releases/download/[^\"']+/mihomo-${TARGETOS}-${TARGETARCH}-compatible-[^\"']+\\.gz" \
          | head -n 1); \
      fi && \
      test -n "${ASSET_PATH}" && \
      curl -fsSL "https://github.com${ASSET_PATH}" | gzip -d > /out/mihomo-opt/mihomo && \
      chmod +x /out/mihomo-opt/mihomo; \
    fi

# Stage 3: Final single runtime image (caddy:2-alpine)
FROM caddy:2-alpine
RUN apk add --no-cache tzdata ca-certificates

WORKDIR /app
COPY --from=backend-builder /out/main /app/main
COPY --from=backend-builder /out/mihomo-opt/ /usr/local/bin/
COPY --from=frontend-builder /src/frontend/bin /app/web
COPY docker/Caddyfile /etc/caddy/Caddyfile
COPY docker/entrypoint.sh /app/entrypoint.sh
RUN chmod +x /app/main /app/entrypoint.sh

ENV APP_ENV=prod \
    PORT=7901 \
    CADDY_PORT=80 \
    GIN_MODE=release \
    LOG_LEVEL=info \
    DB_PATH=./data/sub.db \
    CORS_ORIGINS=* \
    TZ=Asia/Shanghai

VOLUME ["/data"]
EXPOSE 80

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -q -O /dev/null "http://127.0.0.1:${CADDY_PORT}/api/health" || exit 1

ENTRYPOINT ["/app/entrypoint.sh"]
