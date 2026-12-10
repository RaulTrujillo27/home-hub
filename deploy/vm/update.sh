#!/bin/sh
# Actualiza el hub a la última versión publicada (etiqueta de HUB_IMAGE_TAG,
# por defecto "stable", que solo cambia al publicar una versión vX.Y.Z).
#
#   sudo /opt/hub/update.sh          # lo que hace el temporizador cada noche
#   sudo /opt/hub/update.sh --force  # actualizar ya, sin exigir copia reciente
#
# Sin --force solo actualiza si la última copia de seguridad correcta tiene
# menos de 1 h: el hub toca la marca
# .hub_state/last_backup_ok del volumen de datos tras cada copia correcta.
#
# Solo toca el servicio hub: el motor del asistente (assistant-llm, perfil
# opcional) va fijado por digest y no se actualiza aquí; cambiar su versión
# o el modelo = PR (deploy/README.md, «Asistente»).
set -eu

cd /opt/hub
force=0
[ "${1:-}" = "--force" ] && force=1
max_age=3600

log() { echo "hub-update: $*"; }

image=$(docker compose config --images | grep '/home-hub:' | head -n 1)
if [ -z "$image" ]; then
  log "no encuentro la imagen del hub en compose.yaml"
  exit 1
fi

docker compose pull --quiet hub
container=$(docker compose ps -q hub || true)
running=""
[ -n "$container" ] && running=$(docker inspect -f '{{.Image}}' "$container")
pulled=$(docker image inspect -f '{{.Id}}' "$image")
if [ "$running" = "$pulled" ]; then
  log "ya está en la última versión publicada"
  exit 0
fi

if [ "$force" -eq 0 ]; then
  marker="$(docker volume inspect -f '{{ .Mountpoint }}' hub_pb_data)/.hub_state/last_backup_ok"
  if [ ! -f "$marker" ]; then
    log "no consta ninguna copia de seguridad correcta: no se actualiza (revisa las copias o usa --force)"
    exit 1
  fi
  age=$(( $(date +%s) - $(stat -c %Y "$marker") ))
  if [ "$age" -gt "$max_age" ]; then
    log "la última copia correcta es de hace ${age} s (máximo ${max_age}): no se actualiza"
    exit 1
  fi
fi

log "aplicando la versión nueva"
docker compose up -d --remove-orphans hub
container=$(docker compose ps -q hub)
status=""
for _ in $(seq 1 30); do
  status=$(docker inspect -f '{{.State.Health.Status}}' "$container")
  [ "$status" = "healthy" ] && break
  sleep 10
done
if [ "$status" != "healthy" ]; then
  log "la versión nueva no está sana (estado: ${status}); vuelve atrás según deploy/README.md"
  exit 1
fi
docker image prune -f >/dev/null
log "actualizado correctamente"
