#!/bin/sh
# Instala o actualiza en la VM los ficheros de despliegue de este repo.
# Idempotente. Lo ejecuta cloud-init al crear la VM; después, tras cambiar
# deploy/ en el repo:
#   sudo git -C /opt/hub-src pull && sudo sh /opt/hub-src/deploy/vm/install.sh
# Nunca toca /opt/hub/.env ni /opt/hub/tailscale.env (secretos, solo ajusta
# sus permisos) ni los volúmenes de datos.
set -eu

src=$(cd "$(dirname "$0")/.." && pwd)
dst=/opt/hub

install -d -m 0750 "$dst" "$dst/tailscale"
install -m 0644 "$src/compose.yaml" "$dst/compose.yaml"
install -m 0644 "$src/tailscale/serve.json" "$dst/tailscale/serve.json"
install -m 0755 "$src/vm/update.sh" "$dst/update.sh"
install -m 0755 "$src/scripts/fetch-model.sh" "$dst/fetch-model.sh"
for unit in hub.service hub-update.service hub-update.timer; do
  install -m 0644 "$src/vm/$unit" "/etc/systemd/system/$unit"
done

systemctl daemon-reload
systemctl enable hub.service hub-update.timer
systemctl start hub-update.timer

if [ -f "$dst/tailscale.env" ]; then
  chmod 600 "$dst/tailscale.env"
fi
if [ -f "$dst/.env" ]; then
  chmod 600 "$dst/.env"
  (cd "$dst" && docker compose up -d --remove-orphans)
  systemctl start hub.service
  echo "Hub en marcha. Estado: docker compose -f $dst/compose.yaml ps"
else
  echo "Falta $dst/.env (copia de .env.example rellenada, permisos 600)."
  echo "Cuando esté: sudo systemctl start hub"
fi
