# syntax=docker/dockerfile:1

ARG GO_VERSION=1.26

# Stage 1 — build
FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-alpine AS build

ARG TARGETOS
ARG TARGETARCH

# Sem CGO: o driver SQLite (modernc) e o chromedp são Go puro, e o binário sai estático.
ENV CGO_ENABLED=0

WORKDIR /src

# Dependências primeiro: esta camada só é refeita quando go.mod ou go.sum mudam.
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY cmd ./cmd
COPY internal ./internal

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/collector ./cmd/collector

# Stage 2 — test (opcional): docker build --target test .
# Não entra na imagem final e não roda no build normal.

FROM build AS test

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go vet ./... && go test ./...


# Stage 3 — runtime
FROM alpine:3 AS runtime

LABEL org.opencontainers.image.authors="scarlxrd" \
      org.opencontainers.image.source="https://github.com/Sc4rlxrd/datacollector-go"

# UID/GID 1000 costumam ser os do primeiro usuário do host:
# assim a pasta ./data montada fica gravável pelo coletor.
ARG UID=1000
ARG GID=1000

RUN apk add --no-cache ca-certificates \
    && addgroup -g ${GID} app \
    && adduser -D -u ${UID} -G app app \
    && mkdir -p /app/data \
    && chown -R app:app /app

WORKDIR /app

COPY --from=build --chown=app:app /out/collector /app/collector

# A watchlist (urls.txt) não entra na imagem: é montada por volume.
ENV COLLECTOR_URLS_FILE=/app/urls.txt \
    COLLECTOR_DB_PATH=/app/data/price-monitor.db \
    COLLECTOR_OUTPUT_FILE=/app/data/precos.json

USER app

ENTRYPOINT ["/app/collector"]