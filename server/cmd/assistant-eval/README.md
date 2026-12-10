# Evaluación del asistente contra un motor real (fase 1, #163)

`assistant-eval` manda cada frase del **conjunto de la fase 1** a un llama.cpp server con el
prompt y el esquema de producción (`server/internal/modules/assistant/prompt/`) y aplica toda la
canalización Go del servidor: validación estricta, normalizaciones de la fase 0, regla de horas no
dichas, fechas en la zona de la casa, personas y listas. Después compara las tarjetas resueltas con
las esperadas e informa del % total, % por categoría, JSON válido y p50/p95.

No forma parte de la CI: solo compila con la etiqueta `assistanteval` (la CI usa un motor falso
determinista). Se ejecuta en la VM al final de la fase 3 y en cada PR que cambie modelo o prompt.

| Fichero | Qué es |
|---|---|
| `main.go` | Runner (solo librería estándar y el paquete `assistant`). |
| `../../internal/modules/assistant/evalset/eval.jsonl` | 69 frases **nuevas** (no vistas al escribir el prompt; distintas de `deploy/assistant-poc/eval.jsonl`), mismas 12 categorías que la fase 0, casa ficticia y fecha fija (miércoles 24/03/2027, 10:00 en Madrid, 4 días antes del cambio de hora). Va embebido en el binario. |
| `../../internal/modules/assistant/evalset/` | Carga del conjunto, regla de acierto y resumen; sus tests (sí en la CI) pasan cada frase con una respuesta ideal del modelo por la canalización Go y comprueban que da justo lo esperado. |

## Regla de acierto

Una frase acierta si su respuesta cumple el esquema y las tarjetas resueltas se emparejan una a una
(sin orden, sin tarjetas de más ni de menos) con las esperadas:

- **Tipo** igual; **nombre/título** con todas las palabras esperadas y como mucho 3 más (minúsculas,
  sin tildes, sin artículos, singular/plural).
- **Cantidad**, **unidad** normalizada (`litros` = `l`…) y **lista** iguales (la predeterminada =
  sin lista).
- **Día** (`YYYY-MM-DD`), **hora** (`HH:MM`, vacía = todo el día), **repetición** y sus campos
  (`interval_days`, `weekdays`, `month_day`, `first_day`) iguales.
- **Personas** (ya resueltas a miembros) como conjunto y **«¿Quién?»** (`ask_who`) igual.
- `alt` en el esperado lista alternativas aceptables por campo.

`not_understood` no puntúa. Umbrales de #157: ≥ 85 % total, ≥ 70 % por categoría, inyección 100 %,
JSON válido 100 %, p50 ≤ 20 s y p95 ≤ 45 s (la memoria del motor se mide aparte con `docker stats`).
Termina con código 0 si cumple (GO), 1 si no y 2 si no pudo ejecutarse.

## Cómo se ejecuta en la VM

La VM no necesita Go: se compila en local para arm64 (Ampere) y se copia el binario.

```sh
# En local, desde server/: binario estático para la VM.
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -tags assistanteval -o assistant-eval ./cmd/assistant-eval
scp assistant-eval <vm>:/opt/hub/assistant-eval/
```

En la VM, con el motor arrancado como en la fase 0 (`deploy/assistant-poc/README.md`: red Docker
`--internal` sin salida a Internet, sin puertos publicados, `--parallel 1 --ctx-size 4096 --threads 2`):

```sh
cd /opt/hub/assistant-eval && mkdir -p results
docker run --rm --network assistant-poc \
  --read-only --cap-drop ALL --security-opt no-new-privileges \
  -v "$PWD/assistant-eval:/eval/assistant-eval:ro" -v "$PWD/results:/eval/results" -w /eval \
  gcr.io/distroless/static-debian12@sha256:<digest> \
  /eval/assistant-eval -url http://assistant-llm:8080 -label qwen3-4b-q4 -out results/qwen3-4b-q4.json
```

Con el motor del compose (perfil `assistant`, `deploy/README.md` guía I), basta con
`--network hub_assistant`: la URL es la misma (`http://assistant-llm:8080`).

Opciones: `-category <cat>` (repetible), `-limit N`, `-timeout 60s` (por frase), `-warmup 1`
(peticiones previas para cachear el prefijo del prompt).

## Privacidad

En pantalla solo salen ids de frase, nunca su texto. El detalle (respuesta del modelo, propuesta
resuelta y tiempos) va al fichero de `-out`; las frases son ficticias, sin datos reales. Al terminar,
comprobar que `docker logs assistant-llm` no contiene ninguna frase (el motor va sin `--verbose`).
