# syntax=docker/dockerfile:1

# --- Argumentos globales (solo tiempo de build; seleccionan imágenes base) ---
ARG GO_VERSION=1.23
ARG ALPINE_VERSION=3.21

# ==============================================================================
# Etapa 1: builder (compilación aislada; se descarta al generar la imagen final)
# ==============================================================================
FROM golang:${GO_VERSION}-alpine AS builder

ARG APP_VERSION=1.0.0
ARG BUILD_DATE=unknown

WORKDIR /src

# 1) Se copian primero los manifiestos de dependencias para maximizar caché de capas.
#    Si existe go.sum en el repositorio se verifica integridad criptográfica;
#    si aún no se generó en el host, se descarga y crea go.sum dentro de la etapa.
COPY go.mod go.sum* ./
RUN if [ -f go.sum ]; then \
        go mod download && go mod verify; \
    else \
        go get github.com/lib/pq@v1.10.9; \
    fi

# 2) Se copia únicamente el código necesario para compilar.
COPY cmd/ ./cmd/

# 3) Binario estático sin CGO (-trimpath elimina rutas locales; -s -w quita tabla de símbolos y DWARF).
RUN CGO_ENABLED=0 GOOS=linux go build \
    -trimpath \
    -ldflags="-s -w -X main.version=${APP_VERSION} -X main.buildDate=${BUILD_DATE}" \
    -o /out/server ./cmd/server

# ==============================================================================
# Etapa 2: runtime (imagen mínima endurecida para ejecución)
# ==============================================================================
FROM alpine:${ALPINE_VERSION} AS runtime

ARG APP_VERSION=1.0.0
ARG BUILD_DATE=unknown

LABEL org.opencontainers.image.title="tareas-api" \
      org.opencontainers.image.description="API REST multicapa en Go con PostgreSQL (multi-stage)" \
      org.opencontainers.image.version="${APP_VERSION}" \
      org.opencontainers.image.created="${BUILD_DATE}"

# Certificados TLS, zonas horarias y usuario no-root con UID/GID fijos.
# --no-cache evita almacenar índices de apk en la capa.
RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -g 10001 -S appgroup && \
    adduser -u 10001 -S appuser -G appgroup -h /app -s /sbin/nologin

WORKDIR /app

# Se transfiere exclusivamente el binario compilado desde 'builder'.
COPY --from=builder --chown=10001:10001 /out/server /app/server

# Variables por defecto NO sensibles disponibles en tiempo de ejecución.
ENV APP_ENV=production \
    APP_PORT=8080 \
    LOG_LEVEL=info

# Ejecución sin privilegios (mitiga escalación ante compromiso de la aplicación).
USER 10001:10001

EXPOSE 8080

# Healthcheck autocontenido ejecutado por el propio binario (sin curl/wget).
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 \
    CMD ["/app/server", "-healthcheck"]

# Forma exec (arreglo JSON): el proceso queda como PID 1 y recibe SIGTERM directamente.
ENTRYPOINT ["/app/server"]
CMD ["-greeting", "API REST Multicapa (modo por defecto)"]