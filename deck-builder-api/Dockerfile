# syntax=docker/dockerfile:1
# Build multi-stage: binario estático (CGO off) + runtime mínimo Alpine con
# usuario no root. El spec OpenAPI y las migraciones viajan embebidos en el
# binario: la imagen no necesita archivos sueltos.

FROM golang:1.27-alpine AS builder
WORKDIR /src

# Capa de dependencias: se cachea mientras go.mod/go.sum no cambien.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux \
    go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api \
 && CGO_ENABLED=0 GOOS=linux \
    go build -trimpath -ldflags="-s -w" -o /out/sync ./cmd/sync \
 && CGO_ENABLED=0 GOOS=linux \
    go build -trimpath -ldflags="-s -w" -o /out/demoseed ./cmd/demoseed

FROM alpine:3.22
# ca-certificates: por si la app u operaciones necesitan TLS de salida
# (p. ej. sslmode=require contra un PostgreSQL gestionado).
# wget: lo usa el healthcheck del contenedor.
RUN apk add --no-cache ca-certificates wget \
    && adduser -D -u 10001 app \
    && mkdir -p /var/lib/deckbuilder/media && chown app /var/lib/deckbuilder/media

COPY --from=builder /out/api /usr/local/bin/api
# Sincronización del catálogo de cartas (se corre aparte: docker compose run).
COPY --from=builder /out/sync /usr/local/bin/sync
# Mazos de ejemplo de la demo (se corre una vez, después del primer sync).
COPY --from=builder /out/demoseed /usr/local/bin/demoseed

USER app
ENV PORT=8080
# Imágenes de cartas que el proveedor no deja enlazar (montar un volumen).
ENV MEDIA_DIR=/var/lib/deckbuilder/media
EXPOSE 8080

# Sin shell: el healthcheck se define en docker-compose.yml (wget de busybox).
ENTRYPOINT ["/usr/local/bin/api"]
