#!/usr/bin/env bash
# CI: comprueba una imagen ya cargada en el Docker local.
#   1. sin secretos en metadatos, historial ni ficheros;
#   2. arranca y pasa su HEALTHCHECK;
#   3. el binario resuelve zonas horarias en un sistema sin tzdata;
#   4. sirve la web embebida y oculta el panel a Funnel.
# Uso: deploy/scripts/smoke-test.sh <imagen>
set -euo pipefail

image="$1"
name="hub-smoke-$$"
port=18090
busybox="busybox:1.37.0-musl@sha256:f6a95d611e0a8780fabdb2aec43e31275b2720dfefa3e41b16835bfc42454478"
work=$(mktemp -d)
cleanup() {
  docker rm -f "$name" "$name-files" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT
fail() {
  echo "FALLO: $*" >&2
  docker logs "$name" 2>&1 | tail -n 50 >&2 || true
  exit 1
}

echo "1. Secretos"
secret_re='SMTP_PASSWORD|S3_SECRET|S3_ACCESS_KEY|TS_AUTHKEY|tskey-|VAPID_PRIVATE_KEY|HUB_BACKUP_PING_URL|hc-ping'
{ docker image inspect "$image"; docker history --no-trunc "$image"; } > "$work/meta"
if grep -Eq "$secret_re" "$work/meta"; then
  fail "la configuración o el historial de la imagen mencionan un secreto"
fi
docker create --name "$name-files" "$image" >/dev/null
docker export "$name-files" | tar -t > "$work/files"
docker rm "$name-files" >/dev/null
grep -Eq '(^|/)\.env' "$work/files" && fail "la imagen contiene un fichero .env"
grep -qx 'app/hub' "$work/files" || fail "falta /app/hub"
if grep -Eq '(^|/)(bin/)?(sh|bash|curl|wget)$' "$work/files"; then
  fail "la imagen no debe llevar shell ni clientes HTTP"
fi

echo "2. Arranque y comprobación de salud"
# Mismas restricciones que deploy/compose.yaml.
docker run -d --name "$name" -p "127.0.0.1:$port:8090" \
  --read-only --tmpfs /tmp --cap-drop ALL --security-opt no-new-privileges:true \
  -e HUB_TRUSTED_PROXY_HEADER=X-Forwarded-For "$image" >/dev/null
status=""
for _ in $(seq 1 40); do
  status=$(docker inspect -f '{{.State.Health.Status}}' "$name")
  [ "$status" = "healthy" ] && break
  [ "$(docker inspect -f '{{.State.Running}}' "$name")" = "true" ] || fail "el contenedor se ha parado"
  sleep 3
done
[ "$status" = "healthy" ] || fail "no llega a healthy (estado: $status)"

echo "3. Zonas horarias sin tzdata del sistema"
docker cp "$name:/app/hub" "$work/hub"
docker run --rm --network host -v "$work/hub:/hub:ro" "$busybox" \
  sh -c "test ! -e /usr/share/zoneinfo && /hub healthcheck http://127.0.0.1:$port/api/health" \
  || fail "el binario no resuelve Europe/Madrid sin tzdata del sistema"

echo "4. Web embebida y panel privado"
base="http://127.0.0.1:$port"
curl -fsS -o "$work/index.html" "$base/" || fail "no responde en /"
grep -qi '<!doctype html' "$work/index.html" || fail "no sirve la web embebida"
code=$(curl -s -o /dev/null -w '%{http_code}' -H 'Tailscale-Funnel-Request: ?1' "$base/_/")
[ "$code" = "404" ] || fail "el panel responde $code por Funnel (esperado 404)"
code=$(curl -s -o /dev/null -w '%{http_code}' -H 'X-Forwarded-For: 203.0.113.7' "$base/_/")
[ "$code" = "404" ] || fail "el panel responde $code a una IP pública tras el proxy (esperado 404)"
code=$(curl -s -o /dev/null -w '%{http_code}' "$base/_/")
[ "$code" = "200" ] || fail "el panel responde $code en privado (esperado 200)"

echo "smoke OK: $image"
