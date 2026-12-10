#!/bin/sh
# Deja el modelo del asistente en el volumen hub_assistant_models (fuera de la
# imagen, del repo y de la copia de seguridad): descarga una revisión fijada
# de Hugging Face y comprueba su SHA-256; si no cuadra, lo borra y falla.
# Si el modelo ya está y su SHA-256 es correcto, no hace nada.
#
#   sudo /opt/hub/fetch-model.sh                   # descargar (o comprobar)
#   sudo /opt/hub/fetch-model.sh --from <fichero>  # reutilizar un .gguf ya
#                                                  # descargado (se comprueba)
#
# Los valores fijados son los de abajo (los mismos que compose.yaml y
# .env.example; la CI comprueba que coinciden). Cambiar de modelo = PR que
# cambia los tres sitios. ASSISTANT_MODEL_* en /opt/hub/.env los sustituyen
# (solo para probar otro modelo).
# Pruebas sin Docker: ASSISTANT_MODELS_DIR=<carpeta> y HUB_ENV_FILE=<fichero>.
set -eu

model_repo=unsloth/Qwen3-4B-Instruct-2507-GGUF
model_revision=a06e946bb6b655725eafa393f4a9745d460374c9
model_file=Qwen3-4B-Instruct-2507-Q4_K_M.gguf
model_sha256=3605803b982cb64aead44f6c1b2ae36e3acdb41d8e46c8a94c6533bc4c67e597

env_file=${HUB_ENV_FILE:-/opt/hub/.env}
volume=hub_assistant_models

log() { echo "fetch-model: $*"; }
fail() {
  echo "fetch-model: $*" >&2
  exit 1
}

# Lee KEY=valor de .env sin ejecutarlo (última aparición, sin comillas).
env_value() {
  [ -r "$env_file" ] || return 0
  sed -n "s/^$1=//p" "$env_file" | tail -n 1 | sed "s/^[\"']//; s/[\"']\$//"
}

from=""
while [ $# -gt 0 ]; do
  case "$1" in
    --from)
      [ $# -ge 2 ] || fail "--from necesita la ruta de un fichero .gguf"
      from=$2
      shift 2
      ;;
    -h | --help)
      sed -n '2,15p' "$0"
      exit 0
      ;;
    *) fail "opción desconocida: $1 (usa --help)" ;;
  esac
done

v=$(env_value ASSISTANT_MODEL_REPO) && [ -n "$v" ] && model_repo=$v
v=$(env_value ASSISTANT_MODEL_REVISION) && [ -n "$v" ] && model_revision=$v
v=$(env_value ASSISTANT_MODEL_FILE) && [ -n "$v" ] && model_file=$v
v=$(env_value ASSISTANT_MODEL_SHA256) && [ -n "$v" ] && model_sha256=$v

echo "$model_repo" | grep -Eqx '[A-Za-z0-9._-]+/[A-Za-z0-9._-]+' ||
  fail "ASSISTANT_MODEL_REPO debe ser <usuario>/<repositorio>"
echo "$model_revision" | grep -Eqx '[0-9a-f]{40}' ||
  fail "ASSISTANT_MODEL_REVISION debe ser un commit completo (40 caracteres hexadecimales)"
echo "$model_file" | grep -Eqx '[A-Za-z0-9][A-Za-z0-9._-]*\.gguf' ||
  fail "ASSISTANT_MODEL_FILE debe ser un nombre de fichero .gguf sin carpetas"
echo "$model_sha256" | grep -Eqx '[0-9a-f]{64}' ||
  fail "ASSISTANT_MODEL_SHA256 debe tener 64 caracteres hexadecimales en minúscula"

if [ -n "${ASSISTANT_MODELS_DIR:-}" ]; then
  dir=$ASSISTANT_MODELS_DIR
  mkdir -p "$dir"
else
  [ "$(id -u)" -eq 0 ] || fail "ejecútalo con sudo (escribe en el volumen de Docker)"
  if ! docker volume inspect "$volume" >/dev/null 2>&1; then
    # Con las etiquetas de compose, que luego lo usa como suyo sin avisos.
    docker volume create \
      --label com.docker.compose.project=hub \
      --label com.docker.compose.volume=assistant_models \
      "$volume" >/dev/null
  fi
  dir=$(docker volume inspect -f '{{ .Mountpoint }}' "$volume")
fi
# El motor corre sin root: carpeta y modelo legibles por todos, no escribibles.
chmod 0755 "$dir"

sha_ok() { echo "$model_sha256  $1" | sha256sum -c --status -; }

target="$dir/$model_file"
if [ -f "$target" ]; then
  if sha_ok "$target"; then
    chmod 0644 "$target"
    log "el modelo ya está y su SHA-256 es correcto: $model_file"
    exit 0
  fi
  log "el modelo del volumen no coincide con el SHA-256 esperado: se borra"
  rm -f "$target"
fi

tmp="$dir/.$model_file.part"
trap 'rm -f "$tmp"' EXIT INT TERM
rm -f "$tmp"
if [ -n "$from" ]; then
  [ -f "$from" ] || fail "no existe el fichero: $from"
  log "copiando el modelo desde $from"
  cp "$from" "$tmp"
else
  log "descargando $model_repo $model_file (revisión $model_revision)"
  curl -fL --proto '=https' --proto-redir '=https' --retry 3 \
    --connect-timeout 30 --speed-limit 1024 --speed-time 120 \
    -o "$tmp" "https://huggingface.co/$model_repo/resolve/$model_revision/$model_file"
fi

log "comprobando el SHA-256"
if ! sha_ok "$tmp"; then
  rm -f "$tmp"
  fail "el SHA-256 no coincide con el esperado: fichero borrado, no se usa"
fi
chmod 0644 "$tmp"
mv "$tmp" "$target"
log "modelo listo: $model_file"
