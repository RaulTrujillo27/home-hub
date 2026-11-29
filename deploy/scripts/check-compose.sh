#!/usr/bin/env bash
# CI: valida deploy/compose.yaml con un .env de ejemplo y comprueba que el
# hub no publica puertos fuera del loopback ni tailscale publica ninguno.
# Uso (desde la raíz del repo): deploy/scripts/check-compose.sh
set -euo pipefail

compose=deploy/compose.yaml
env_file=deploy/.env
created=0
if [ ! -f "$env_file" ]; then
  cp .env.example "$env_file"
  created=1
fi
trap 'if [ "$created" -eq 1 ]; then rm -f "$env_file"; fi' EXIT

docker compose -f "$compose" config --quiet
cfg=$(docker compose -f "$compose" config --format json)

public=$(echo "$cfg" | jq '[.services.hub.ports[]? | select(.host_ip != "127.0.0.1")] | length')
if [ "$public" != "0" ]; then
  echo "hub publica puertos fuera de 127.0.0.1" >&2
  exit 1
fi
if [ "$(echo "$cfg" | jq '.services.tailscale.ports // [] | length')" != "0" ]; then
  echo "tailscale no debe publicar puertos (Funnel es saliente)" >&2
  exit 1
fi
echo "$cfg" | jq -e '.services.hub.environment.HUB_TRUSTED_PROXY_HEADER == "X-Forwarded-For"' >/dev/null
# La clave de Tailscale solo la ve el contenedor tailscale.
if echo "$cfg" | jq -e '.services.hub.environment | has("TS_AUTHKEY")' >/dev/null; then
  echo "el hub no debe recibir TS_AUTHKEY" >&2
  exit 1
fi
echo "$cfg" | jq -e '.services.hub.image | startswith("ghcr.io/raultrujillo27/home-hub:")' >/dev/null
echo "compose OK"
