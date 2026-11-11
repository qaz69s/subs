# syntax=docker/dockerfile:1
# ---- 1. frontend ----
FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

# ---- 2. backend (static, CGO-free) ----
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY third_party ./third_party
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/clash-sub ./cmd/clash-sub \
 && mkdir -p /out/data

# ---- 3. runtime: distroless, non-root ----
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/clash-sub /app/clash-sub
COPY --from=build --chown=65532:65532 /out/data /data
ENV APP_LISTEN=127.0.0.1:8080 \
    APP_DATA_DIR=/data \
    TZ=Asia/Shanghai
USER 65532:65532
VOLUME ["/data"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/app/clash-sub", "-healthcheck"]
ENTRYPOINT ["/app/clash-sub"]
