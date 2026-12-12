# syntax=docker/dockerfile:1
# Imagen de producción multi-arquitectura (linux/arm64 para Oracle, linux/amd64
# para el plan B y la CI). Se construye desde la raíz del repo:
#   docker buildx build -f deploy/Dockerfile --platform linux/arm64,linux/amd64 .
# Las etapas de compilación corren en la arquitectura de la máquina que
# construye ($BUILDPLATFORM) y Go compila de forma cruzada: sin emulación.
# Exclusiones del contexto: deploy/Dockerfile.dockerignore (nunca entra .env).

FROM --platform=$BUILDPLATFORM node:26.14.0-alpine@sha256:454d0b047f8c94058fee4e5c4c05c6ff84eb61989321c334cbb6f343f295a9eb AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS server
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src/server
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
COPY --from=web /src/web/dist ./internal/webui/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/hub ./cmd/hub
# Carpeta de datos con el usuario sin privilegios de la imagen final: un
# volumen nuevo copia este dueño y el servidor puede escribir en él.
RUN mkdir -p /out/pb_data

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
ARG VERSION=dev
LABEL org.opencontainers.image.title="Hub Familiar" \
      org.opencontainers.image.version="$VERSION"
WORKDIR /app
COPY --from=server /out/hub /app/hub
COPY --from=server --chown=65532:65532 /out/pb_data /app/pb_data
USER 65532:65532
EXPOSE 8090
VOLUME ["/app/pb_data"]
# Sin shell ni curl en la imagen: el propio binario hace la comprobación.
HEALTHCHECK --interval=30s --timeout=10s --start-period=60s --retries=3 \
  CMD ["/app/hub", "healthcheck"]
ENTRYPOINT ["/app/hub", "serve", "--http=0.0.0.0:8090", "--dir=/app/pb_data"]
