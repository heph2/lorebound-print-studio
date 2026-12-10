# syntax=docker/dockerfile:1
FROM golang:1.25-trixie@sha256:2c4c60ef415fbfa5e90300722293bef36c5e63fae17570ce18f580af933dbd73 AS toolchain
RUN apt-get update && apt-get install -y --no-install-recommends libvips-dev ca-certificates && rm -rf /var/lib/apt/lists/*
WORKDIR /workspace/backend

FROM node:24-bookworm-slim@sha256:115c0283a4266dd3efe6c0cd3841738842d8fd66fb8b4fd2eebbaee2ff7d27b8 AS frontend
WORKDIR /build/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run check && npm run build

FROM toolchain AS backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /build/studio ./cmd/studio

FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0 AS runtime
RUN apt-get update && apt-get install -y --no-install-recommends libvips42t64 ca-certificates && rm -rf /var/lib/apt/lists/* \
 && groupadd --gid 10001 studio && useradd --uid 10001 --gid studio --no-create-home studio \
 && mkdir -p /data /app/web && chown -R studio:studio /data /app
COPY --from=backend /build/studio /app/studio
COPY --from=frontend /build/frontend/dist /app/web
ENV DATA_DIR=/data WEB_DIR=/app/web LISTEN_ADDR=0.0.0.0:8080 VIPS_CONCURRENCY=2 GOMEMLIMIT=1GiB
USER 10001:10001
WORKDIR /app
EXPOSE 8080
VOLUME ["/data"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/app/studio", "healthcheck"]
ENTRYPOINT ["/app/studio"]
