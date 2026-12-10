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

# Asistente apagado (sin perfil): no hay motor y el hub no recibe su URL.
if echo "$cfg" | jq -e '.services | has("assistant-llm")' >/dev/null; then
  echo "assistant-llm solo debe existir con el perfil assistant" >&2
  exit 1
fi
echo "$cfg" | jq -e '.services.hub.environment.HUB_ASSISTANT_URL == ""' >/dev/null ||
  { echo "sin perfil, HUB_ASSISTANT_URL debe ir vacía" >&2; exit 1; }

# Asistente encendido (perfil assistant): motor aislado y por debajo del hub.
COMPOSE_PROFILES=assistant docker compose -f "$compose" config --quiet
acfg=$(COMPOSE_PROFILES=assistant docker compose -f "$compose" config --format json)
check() {
  if ! echo "$acfg" | jq -e "$1" >/dev/null; then
    echo "asistente: $2" >&2
    exit 1
  fi
}
check '.services.hub.environment.HUB_ASSISTANT_URL == "http://assistant-llm:8080"' "el hub debe recibir la URL del motor"
check '.services["assistant-llm"].profiles == ["assistant"]' "el motor debe ir solo en el perfil assistant"
check '.services["assistant-llm"].image | test("@sha256:[0-9a-f]{64}$")' "la imagen del motor debe ir fijada por digest"
check '(.services["assistant-llm"].ports // []) | length == 0' "el motor no publica puertos"
check '.services["assistant-llm"].networks | keys == ["assistant"]' "el motor solo va en la red assistant"
check '.networks.assistant.internal == true' "la red assistant debe ser internal (sin Internet)"
check '.services.tailscale.networks | has("assistant") | not' "tailscale no entra en la red assistant"
check '.services["assistant-llm"].read_only == true' "el motor debe ir read_only"
check '.services["assistant-llm"].cap_drop == ["ALL"]' "el motor no lleva capacidades"
check '.services["assistant-llm"].security_opt | index("no-new-privileges:true") != null' "el motor necesita no-new-privileges"
check '.services["assistant-llm"].user != null and .services["assistant-llm"].user != "0" and (.services["assistant-llm"].user | startswith("0:") | not)' "el motor no corre como root"
check '.services["assistant-llm"].mem_limit != null' "el motor necesita mem_limit"
check '.services["assistant-llm"].cpu_shares < (.services.hub.cpu_shares // 1024)' "el motor debe tener menos prioridad de CPU que el hub"
check '.services["assistant-llm"].oom_score_adj > (.services.hub.oom_score_adj // 0)' "ante falta de memoria debe caer antes el motor"
check '.services["assistant-llm"].command | (index("--verbose") == null and index("-v") == null and index("--metrics") == null and index("--slots") == null and index("--no-slots") != null and index("--no-webui") != null)' "endpoints de depuración y logs detallados desactivados"
check '.services["assistant-llm"].logging.options["max-size"] != null' "logs del motor rotados"
check '.services["assistant-llm"].volumes | map(select(.target == "/models")) | .[0].read_only == true' "el modelo se monta en solo lectura"
check '(.services.hub.depends_on // {}) | has("assistant-llm") | not' "el hub no depende del motor para arrancar"

# Modelo fijado: compose.yaml, fetch-model.sh y .env.example dicen lo mismo.
model_file=$(echo "$acfg" | jq -r '.services["assistant-llm"].command[1] | sub("^/models/"; "")')
for key in FILE SHA256 REVISION REPO; do
  example=$(sed -n "s/^# *ASSISTANT_MODEL_${key}=//p" .env.example)
  lower=$(echo "$key" | tr '[:upper:]' '[:lower:]')
  script=$(sed -n "s/^model_${lower}=//p" deploy/scripts/fetch-model.sh)
  if [ -z "$example" ] || [ "$example" != "$script" ]; then
    echo "ASSISTANT_MODEL_${key}: .env.example y fetch-model.sh no coinciden" >&2
    exit 1
  fi
  if [ "$key" = FILE ] && [ "$example" != "$model_file" ]; then
    echo "ASSISTANT_MODEL_FILE: compose.yaml y .env.example no coinciden" >&2
    exit 1
  fi
done
echo "compose OK"
