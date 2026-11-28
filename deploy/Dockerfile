# syntax=docker/dockerfile:1
# Build desde la raíz del repo:  docker build -f deploy/Dockerfile -t home-hub .

FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.27-alpine AS server
WORKDIR /src/server
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
COPY --from=web /src/web/dist ./internal/webui/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/hub ./cmd/hub

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=server /out/hub /app/hub
EXPOSE 8090
VOLUME ["/app/pb_data"]
ENTRYPOINT ["/app/hub", "serve", "--http=0.0.0.0:8090", "--dir=/app/pb_data"]
