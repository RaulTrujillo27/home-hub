# Asistente (`assistant`)

> Épica #157 (especificación y decisiones D1–D10 en sus comentarios): servidor #163, web #164,
> despliegue #165.

Un miembro escribe una frase («compra leche, el martes dentista a las 17 y que Luis saque la basura
los jueves») y un modelo local (llama.cpp en la red interna) la convierte en **propuestas** para la
compra, el calendario y las tareas. **Nada se guarda hasta confirmar.**

- **Sin colecciones**: ni el texto, ni la respuesta del modelo, ni las propuestas se guardan ni se
  registran en logs (CA-10). Sin eventos de actividad propios: lo confirmado registra los de cada
  módulo igual que a mano (autor = quien confirma; lo de la compra, con origen manual, D7).
- **Dependencias opcionales** `shopping`, `calendar`, `chores` (#161): solo se propone en los que
  estén activos en la casa (CA-2). Activar el asistente no los activa.
- **Permisos**: cualquier miembro con el módulo activo (`modules.Routes`: sin sesión 401; sin
  membership o módulo inactivo 403). `confirm` crea a través de `shopping.Service`,
  `calendar.Service` y `chores.Service`, que vuelven a comprobar membership y módulo activo.

## Rutas (`/api/m/assistant/households/{householdId}`)

| Método y ruta | Cuerpo | Respuesta |
|---|---|---|
| `GET /status` | — | `{ available, busy, modules }`. `available`: motor configurado, encendido y con el modelo cargado. `busy`: otra propuesta en curso. `modules`: destinos activos en la casa (`shopping`, `calendar`, `chores`). |
| `POST /propose` | `{ text }` | `{ items: Card[], not_understood: [{ text, reason }], message? }`. No guarda nada. Errores abajo. |
| `POST /confirm` | `{ items: Card[] }` (las tarjetas que dejó la persona, **sin el texto**) | `{ created: [{ kind, id, link }] }` en el orden recibido; `link` es la página del módulo (`/h/{id}/shopping`…). Todo o nada (D5). No llama al modelo. |

Los cuerpos se leen en estricto: un campo desconocido es un 400 «La petición no es válida».

### `Card`

Mismo formato en la respuesta de `propose` y en el cuerpo de `confirm`. Los campos que no aplican
(o vacíos) no se envían.

| `kind` | Campos |
|---|---|
| `shopping` | `name` (≤ 100), `quantity` (número; ausente o 0 = sin cantidad), `unit` (≤ 20), `list` (id de una lista de la casa; ausente = la predeterminada). |
| `event` | `title` (≤ 100), `day` (`YYYY-MM-DD`, hora local de la casa; **ausente = hay que pedir el día**, `confirm` lo exige), `time` (`HH:MM` local; ausente = todo el día, D6), `repeat` (`none`, `daily`, `weekly`, `monthly`, `yearly`), `people` (ids de miembros; ausente = toda la casa). |
| `chore` | `title` (≤ 60), `repeat` (`once` = una vez, con `first_day` si se dijo un día, si no sin fecha, `every_days` + `interval_days`, `weekdays` + `weekdays` [`mon`…`sun`], `monthly` + `month_day`), `first_day` (`YYYY-MM-DD`; en repetidas ausente = hoy; en `once` ausente = sin fecha; hoy…hoy+366), `people` (ids: tarea fija de esas personas; ausente = cualquiera). |

`ask_who: true` (solo en `propose`): el texto nombraba a alguien que no es de la casa o es ambiguo;
la tarjeta pregunta «¿Quién?». En `confirm` se ignora.

### Errores

| Ruta | Código | Cuándo (mensaje en `message`) |
|---|---|---|
| `propose` | 400 | Texto vacío o solo espacios («Escribe qué quieres apuntar.»), más de 500 caracteres, cuerpo inválido, o ningún destino activo en la casa. |
| `propose` | 429 | Más de 10 propuestas en 10 min por persona o 60 por hora por casa (en memoria, D9). El núcleo traduce todo 429 a «Demasiadas peticiones. Espera un momento y vuelve a intentarlo.». |
| `propose` | 503 | «El asistente está ocupado, prueba en unos segundos.» (una inferencia a la vez en todo el servidor, sin cola) o «El asistente no está disponible ahora mismo.» (motor sin configurar, caído o cargando). |
| `propose` | 504 | «El asistente ha tardado demasiado.» (`HUB_ASSISTANT_TIMEOUT`, 60 s por defecto; también si la persona cancela). |
| `propose` | 200 | Si nada valida: `items: []` y `message: "No he entendido nada que apuntar"` (nunca un 500). |
| `confirm` | 400 | Lista vacía o más de 20 tarjetas; o una tarjeta inválida, con lista o persona que no es de la casa: «Tarjeta N: …» y `data.index` (base 0). No se guarda nada. |
| `confirm` | 403 | Un destino desactivado entre propuesta y confirmación: «Tarjeta N: …» y `data.index`. No se guarda nada. |

## Reglas que aplica Go (el modelo no calcula nada)

**Validación** de la respuesta del modelo: esquema cerrado (`prompt/schema.json`), campos
desconocidos, tipos, enumeraciones, longitudes (las de cada módulo destino), cantidad 0–1000, máximo
20 elementos. Lo inválido va a `not_understood` con el motivo. Se aplican las normalizaciones de la
fase 0: en una tarea, un día en plural / «los X» / «cada X» es una repetición semanal (y «cada día»
diaria), se quita el día si hay repetición y se fusionan elementos idénticos.

**Fechas** (CA-3), desde hoy en la zona de la casa:

- «hoy», «esta tarde/noche/mañana» → hoy; «mañana» → +1; «pasado mañana» → +2.
- Día de la semana («el martes», «el próximo martes», «el martes que viene») → el siguiente
  **estrictamente posterior** a hoy: dicho un martes es el de la semana que viene (D8). «El martes de
  la semana que viene» → el martes de la semana siguiente (lunes a domingo).
- «el finde» → hoy si es sábado o domingo; si no, el sábado siguiente.
- «el día 15» / «el 15» → el próximo día 15 **contando hoy**, en el primer mes que lo tenga.
- «3 de marzo» → este año, o el siguiente si ya pasó (hoy cuenta); «29 de febrero» → el próximo año
  bisiesto. Con año o en ISO («2027-04-02», «2/4/2027»): esa fecha, salvo que ya haya pasado.
- Lo que no encaja (p. ej. «la semana que viene» sin día) no se resuelve: la tarjeta pide el día.
- Hora sin día: hoy, o mañana si esa hora ya pasó.
- En eventos, «los martes» → semanal desde el próximo martes (hoy incluido); «cada día» → diario.
- Tareas: una tarea sin repetición con día dicho («mañana hay que tender la ropa») se propone como
  `once` **con fecha** (`first_day` = ese día, hoy incluido); sin día dicho, `once` sin fecha. Un día
  más allá de 366 días no cabe en `chores`: la tarea queda sin fecha. La hora se descarta. Con
  repetición, el día dicho es `first_day`. «Cada N
  semanas» en un solo día → cada 7·N días desde ese día; en varios días, o cada N meses o cada año →
  `not_understood` (añadir a mano).

**Horas** (condición del propietario): solo se conserva una hora que el texto dice (se compara con
el texto en memoria; el modelo a veces se la inventa). La hora final la decide Go: «de la tarde /
noche» → tarde/noche; «de la mañana / madrugada» → mañana; sin indicación, **1 a 7 = tarde**
(«a las 5» → 17:00) y el resto tal cual. Franja sola: mañana 09:00, mediodía 14:00, tarde 17:00,
noche 21:00. Sin hora: todo el día (D6). Se guarda en UTC al crear (lo convierte `calendar`).

**Personas** (CA-4): minúsculas y sin tildes; apodo exacto → nombre exacto → prefijo único de nombre
o apodo → todas las palabras del mismo miembro («abuela Carmen»). «yo / me / a mí» = quien escribe;
«alguien / cualquiera» = nadie en concreto. Ambiguo o desconocido → sin persona y `ask_who`. Solo
miembros de la casa activa.

**Listas**: nombre exacto o prefijo único entre las de la casa; si no, la predeterminada.

## Web (fase 2, #164)

- Pantalla `/h/:householdId/assistant`: caja «¿Qué hay que apuntar?» (máximo 500 caracteres) con
  ejemplos de los destinos activos; «Proponer» muestra «Pensando…» con el tiempo transcurrido y
  «Cancelar» (aborta la petición y el servidor cancela la inferencia; salir de la pantalla también).
- Tarjetas por destino con «Corregir» (nombre, cantidad y unidad; día, hora, repetición y personas;
  repetición, días y primera vez de una tarea) y «Quitar». Si el texto pedía una lista, la tarjeta
  permite volver a la principal. «Guardar todo» se desactiva sin tarjetas; antes de llamar a
  `confirm` se piden en la tarjeta el día que falta y los datos vacíos. Un 400/403 de `confirm` con
  `data.index` se muestra en esa tarjeta; los errores inesperados van al `ErrorBoundary`.
- Estados: inicial, pensando, nada entendido, ocupado y tiempo agotado (con «Reintentar»), no
  disponible (por `/status` o un 503; con enlaces para apuntarlo a mano y «Volver a comprobar»),
  sin módulos destino activos, sin conexión (no envía nada; el texto se queda), propuesta y
  guardado (con enlaces a cada módulo). Los cambios se anuncian en una región `aria-live`.
- Widget del panel «Apunta algo…»: pasa la frase a la pantalla **en memoria del módulo** (ni en la
  URL ni en `history.state`, que el navegador puede guardar en disco). La frase y las tarjetas solo
  viven en el estado de React: nunca en `localStorage`, IndexedDB ni la caché del service worker
  (que no toca `/api`).
- Sin lista de listas de la compra en la API, la tarjeta no ofrece elegir otra lista por nombre.
- e2e (`web/e2e/assistant.spec.ts`) con un motor falso determinista que arranca
  `web/e2e/launch.mjs` (`HUB_ASSISTANT_URL`).

## Configuración

`HUB_ASSISTANT_URL` (vacía = no disponible; solo `http://`, sin credenciales ni ruta; se valida al
arrancar) y `HUB_ASSISTANT_TIMEOUT` (60 s por defecto): ver [core.md](core.md#variables-de-entorno).
El hub habla con el motor con `net/http` (no `safehttp`: el destino es interno y fijo y nunca lo
elige un usuario), sin seguir redirecciones ni usar proxies del entorno, con respuesta máxima de
64 KB y 512 tokens de salida.

## Motor y modelo

- **Motor:** llama.cpp server (`llama-server`, MIT), imagen oficial `ghcr.io/ggml-org/llama.cpp:server`
  fijada por digest en `deploy/compose.yaml` (multiarquitectura; arm64 nativo en la VM Ampere).
  `--parallel 1 --ctx-size 4096 --threads 2`, sin `--verbose`, sin `/slots`, `/metrics` ni interfaz
  web. Salida restringida por el esquema JSON (`response_format` → gramática).
- **Modelo:** Qwen3-4B-Instruct-2507 (Apache 2.0) en GGUF Q4_K_M (~2,5 GB en disco, ~3,1 GB en
  memoria), de `unsloth/Qwen3-4B-Instruct-2507-GGUF` en una revisión fijada (commit) y con SHA-256
  comprobado por `deploy/scripts/fetch-model.sh`. Elegido en la fase 0 frente a Phi-4-mini (MIT)
  por aciertos (D1; `deploy/assistant-poc/README.md`). Ni el modelo ni el motor van en la imagen
  del hub, en el repo ni en la copia de seguridad.
- **Cambiar de modelo o de versión del motor = PR** con la evaluación (abajo); la actualización
  nocturna no los toca.

## Despliegue (D10)

Perfil opcional `assistant` de `deploy/compose.yaml`, apagado por defecto: con
`COMPOSE_PROFILES=assistant` en el `.env` de la VM se arranca `assistant-llm` y el hub recibe
`HUB_ASSISTANT_URL=http://assistant-llm:8080`; sin él, no existe el motor y `status` dice no
disponible. Guía de encender, apagar, cambiar de modelo y qué hacer si la máquina va justa:
[`deploy/README.md`](../../deploy/README.md) (guía I).

Aislamiento (CA-17, comprobado en la CI por `deploy/scripts/check-compose.sh`): red Docker interna
sin salida a Internet compartida solo con el hub, sin puertos publicados, sin root, solo lectura,
sin capacidades, `mem_limit` 5 GB, `cpu_shares` por debajo del hub y `oom_score_adj` alto (ante
falta de memoria cae el motor, no el hub). El hub no depende del motor para arrancar: si el motor
muere, se apaga o está cargando, `status` dice no disponible y `propose` responde 503 (CA-18).

## Evaluación

Conjunto de 69 frases nuevas y runner fuera de la CI: [`server/cmd/assistant-eval/README.md`](../../server/cmd/assistant-eval/README.md).
Umbrales para encenderlo en producción (#157): ≥ 85 % de frases correctas (≥ 70 % por categoría),
inyección y JSON válido 100 %, p50 ≤ 20 s y p95 ≤ 45 s en la VM, memoria del motor ≤ 5 GB y el hub
respondiendo igual con el motor trabajando. Se repite en cada PR que cambie modelo, prompt o motor.
