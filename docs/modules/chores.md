# Tareas de la casa (`chores`)

Tareas domésticas **que se repiten** (cada N días, ciertos días de la semana o un día al mes), asignadas a una persona fija, por turnos o a cualquiera, con historial de quién hizo qué y cuándo. **Sin puntos, sin marcador, sin tareas sueltas de una vez ni modo sin conexión.** Aviso push «Tareas de hoy» desde E8 (#141). Sin dependencias. Código en `server/internal/modules/chores/` (servidor) y `web/src/modules/chores/` (web). Construido en la épica #7 (E5): servidor #97, web #98, e2e y documentación #99. Decisiones D1–D13 de #7, todas según la recomendación (gate 2, 30/11/2026):

| | Decisión |
|---|---|
| D1 | Repetición: cada N días (1–365), días de la semana (uno o varios) o mensual un día (1–31; si el mes no lo tiene, el último). Primera vez: hoy por defecto. |
| D2 | La siguiente vez: cada N días cuenta **desde el día en que se hace**; días de la semana y mensual siguen el calendario (el primer día que toque después de la vez hecha y de hoy). |
| D3 | Las atrasadas no se acumulan: una sola vez pendiente por tarea. |
| D4 | Cualquier miembro crea, edita y borra. |
| D5 | Cualquiera puede marcar la tarea de otro; el turno avanza desde a quien le tocaba. |
| D6 | Saltar (cuenta como hecha para la fecha, misma persona la próxima vez) y posponer (hasta la vez siguiente como máximo). |
| D7 | Turnos entre las personas elegidas, en orden; quien sale de la casa sale de los turnos (no vuelve solo si regresa); persona fija que sale o turnos vacíos → «Cualquiera». |
| D8 | Vistas Hoy / Semana / Por persona sobre la agenda. |
| D9 | Widget del panel con las tareas de hoy y «Hecho» directo. |
| D10 | Un evento de actividad al **crear** una tarea, sin título. |
| D11 | Sin modo sin conexión. |
| D12 | Historial para siempre; borrar una tarea borra su historial; «Pausar» para dejarla sin perder nada. |
| D13 | Deshacer solo la última marca de cada tarea; devuelve fecha y turno. |

## Datos

Las dos colecciones llevan `household` (relación obligatoria, `cascadeDelete`) e índices que empiezan por `household`.

**Días de la casa.** Una «vez» es un día del calendario de la casa. Se guarda como **las 12:00 de ese día en la zona horaria de la casa, en UTC** (como las fechas de `expenses`): el mediodía nunca cambia de día con el cambio de hora. Para leerla se convierte a la zona de la casa. Si la casa cambia de zona horaria, los días se recalculan al leer; lo guardado no cambia.

**`chores_tasks`** — cada tarea.

| Campo | Tipo | Notas |
|---|---|---|
| `title` | texto | 1–60 caracteres (sin espacios alrededor), sin caracteres de control |
| `icon` | texto | emoji opcional, máx. 16 caracteres |
| `repeat` | `every_days` / `weekdays` / `monthly` | obligatorio |
| `interval_days` | entero | 1–365 con `every_days`; 0 en los demás tipos |
| `weekdays` | lista de `mon`…`sun` | al menos uno con `weekdays` (se guarda en orden de lunes a domingo); vacío en los demás |
| `month_day` | entero | 1–31 con `monthly`; 0 en los demás |
| `due_on` | fecha | la vez pendiente (ver «Días de la casa»). **Solo la mueve el servidor** |
| `assign_mode` | `fixed` / `rotation` / `anyone` | obligatorio |
| `assignee` | relación a `users` | persona fija (solo con `fixed`) |
| `rotation` | relación múltiple a `users`, ordenada | personas de los turnos, máx. 20 (solo con `rotation`) |
| `turn` | relación a `users` | a quién le toca ahora (solo con `rotation`). **Solo lo mueve el servidor** |
| `paused` | bool | pausada: no sale en la agenda ni se puede marcar |
| `created_by` / `updated_by` | relación a `users` | las pone el servidor; `created_by` es inmutable |
| `created` / `updated` | fecha | automáticas |

Como máximo **200 tareas por casa** (incluidas las pausadas): crear la 201 responde 400 «Esta casa ya tiene el máximo de 200 tareas.».

Los parámetros que no corresponden al tipo de repetición o al modo de asignación se vacían al guardar.

**`chores_completions`** — historial (solo lectura por la API).

| Campo | Tipo | Notas |
|---|---|---|
| `task` | relación a `chores_tasks` | obligatoria; al borrar la tarea se borra su historial (D12) |
| `task_title` | texto | copia del título al marcarla |
| `kind` | `done` / `skipped` | hecha o saltada |
| `done_by` | relación a `users` | quién la marcó |
| `due_to` | relación a `users` | a quién le tocaba (vacío = cualquiera) |
| `due_on` | fecha | qué vez era |
| `done_at` | fecha | cuándo se marcó (UTC) |
| `prev_due_on` / `prev_turn` | fecha / relación | estado de la tarea antes de marcar, para deshacer |
| `created` | fecha | automática |

Si se borra una cuenta, las referencias a ella se vacían (PocketBase); una tarea fija o por turnos que se queda sin personas se trata como «Cualquiera».

## Permisos

Todas las reglas parten de `rules.ModuleMember("household", "chores")`: miembro de la casa **y** módulo activo. Con el módulo desactivado nadie lee ni cambia nada (ni por `/api/collections` ni por `/api/m`), pero los datos se conservan y vuelven al reactivarlo.

| Colección | Leer (API y realtime) | Escribir por la API de registros |
|---|---|---|
| `chores_tasks` | miembros | **cualquier miembro** crea, edita y borra (D4); `household` no cambia (tampoco a otra casa del mismo usuario); `created_by`, `updated_by`, `due_on` y `turn` del cuerpo se ignoran al editar |
| `chores_completions` | miembros | nadie (create/update/delete `null`); solo las rutas del módulo |

Hooks del modelo (en cualquier escritura): título, icono, repetición coherente con su tipo, `assignee` y personas **añadidas** a `rotation` miembros de la casa, `household` y `created_by` inmutables, `due_on` normalizado a las 12:00 locales.

Al **crear** por la API: `created_by`/`updated_by` = quien crea; `turn` = la primera persona de `rotation`; `due_on` opcional = primera vez (hoy por defecto). Se acepta `"YYYY-MM-DD"` (ese día de la casa) o un instante (su día en la zona de la casa, p. ej. las 12:00 locales en UTC como en `expenses`). No puede ser anterior a hoy ni de más de un año vista; con días de la semana o mensual se mueve al primer día que toque.

Al **editar**: `updated_by` = quien edita. Si cambia la repetición, el servidor recalcula la vez pendiente **desde hoy**: días de la semana y mensual, el primer día que toque desde hoy; cada N días, la vez actual acotada entre hoy y hoy + N. Si cambia `rotation` y la persona del turno ya no está en ella, el turno pasa a la primera.

Errores (400, en español), p. ej.: «El título es obligatorio.» · «El título no puede superar 60 caracteres.» · «El icono no es válido.» · «Elige cómo se repite la tarea.» · «La repetición debe ser entre 1 y 365 días.» · «Elige al menos un día de la semana.» · «Elige el día del mes (del 1 al 31).» · «Elige a quién le toca la tarea.» · «Elige a la persona a la que le toca.» · «Elige al menos una persona para los turnos.» · «La persona elegida debe ser miembro de la casa.» · «Cada persona de los turnos debe ser miembro de la casa.» · «La primera vez no puede ser anterior a hoy.» · «La primera vez no puede ser dentro de más de un año.»

## Repetición (D1, D2, D3)

- **Cada N días:** la siguiente vez es el día en que se marca + N (hecha tarde o por adelantado).
- **Días de la semana y mensual:** el primer día que toque **después** de la vez marcada y de hoy. «Lunes y jueves» atrasada desde el lunes y hecha el miércoles → jueves; hecha el jueves → el lunes siguiente (no se acumula).
- **Mensual 29, 30 o 31:** en los meses sin ese día, el último (31 → 28 o 29 de febrero, 30 de abril); el mes siguiente vuelve al día elegido.
- **«Hoy»** es el día en la zona de la casa en el momento de marcar (23:59 y 00:01 locales son días distintos, también los días de cambio de hora).
- **Atrasadas:** una sola vez pendiente por tarea; las veces no hechas no se anotan.

## Turnos (D5, D7)

- Con `rotation`, el turno avanza al **marcar como hecha**, a la siguiente persona **después de a quien le tocaba** (aunque la haga otro), en el orden elegido y volviendo al principio.
- **Saltar** no cambia el turno. **Posponer** tampoco.
- Se salta a quien ya no es miembro. Sin nadie válido, la vez es para «Cualquiera» (sin error).
- Al **salir** alguien de la casa (o ser quitado), en la misma transacción: sale de todas las rotaciones de esa casa (si le tocaba, pasa al siguiente); sus tareas fijas pasan a «Cualquiera»; una rotación que se queda vacía pasa a «Cualquiera». Si vuelve a entrar no se reincorpora solo. (Hook del módulo sobre el borrado de `memberships`; el núcleo no cambia.)

## API

Rutas propias bajo `/api/m/chores/households/{householdId}` (`modules.Routes`): sin sesión → 401; sin membership o módulo desactivado → 403; límite de peticiones del núcleo. Una tarea de otra casa → 404 «La tarea no existe.». Solo devuelven datos de la casa de la ruta.

| Método y ruta | Cuerpo | Respuesta |
|---|---|---|
| `POST /tasks/{taskId}/done` | `{ "due_on": "YYYY-MM-DD" }` (la vez que se marca; también vale el `due_on` guardado) | `{ "task": <registro>, "completion": <registro> }` |
| `POST /tasks/{taskId}/skip` | igual | igual, con `kind: "skipped"`; el turno no cambia |
| `POST /tasks/{taskId}/postpone` | `{ "due_on": "YYYY-MM-DD", "to": "YYYY-MM-DD" }` (`to` opcional: por defecto el día siguiente a la vez o a hoy, el que sea posterior) | `{ "task": <registro> }`. Sin entrada en el historial |
| `POST /tasks/{taskId}/undo` | `{ "completion": "<id>" }` | `{ "task": <registro> }`. Borra la entrada y devuelve `due_on` y `turn` a como estaban |
| `GET /agenda` | `from`, `to` (`YYYY-MM-DD`, ambos incluidos; por defecto hoy y hoy + 6; máx. 31 días; `from` entre hoy − 366 y hoy + 366 días) | `Agenda` (abajo) |

Las acciones son **transaccionales**: se relee la tarea dentro de la transacción y, si `due_on` ya no es la vez pendiente (doble toque, otra persona se adelantó), **409** «Esta tarea ya estaba hecha o ha cambiado. Actualiza la lista.» sin escribir nada. Otros errores: 400 «Indica qué vez estás marcando.», «La tarea está en pausa.», «Elige un día válido.», «Elige un día entre hoy y la siguiente vez, después de la fecha prevista.» (posponer: `to` posterior a la vez, no anterior a hoy y como mucho la vez que vendría después), «Indica qué marca quieres deshacer.»; 404 «Esa marca ya no existe.»; 409 «Solo se puede deshacer la última marca de cada tarea.».

`Agenda`:

```json
{
  "from": "2026-11-30", "to": "2026-12-06", "today": "2026-11-30", "timezone": "Europe/Madrid",
  "items": [{
    "task": "<id>", "title": "Sacar la basura", "icon": "🗑️",
    "day": "2026-11-30", "due_on": "2026-11-30 11:00:00.000Z",
    "assign_mode": "rotation", "assignee": "<userId o vacío = cualquiera>",
    "pending": true, "overdue": false
  }]
}
```

- Una entrada por vez: la pendiente (`pending: true`; `overdue: true` si su día es anterior a hoy) y las proyectadas suponiendo que cada una se hace en su día, con a quién le tocaría por turnos.
- Una atrasada sale **una sola vez**, con su día original, si hoy está en el rango.
- Tareas pausadas excluidas. Orden por día, título e id. 400 «El periodo no es válido.» (formato, o `from` a más de 366 días de hoy) o «El periodo debe ser de 1 a 31 días.».

Lectura de tareas e historial con la API de registros (`/api/collections/chores_tasks/records`, `/api/collections/chores_completions/records`, filtrando por `household`; el historial por `done_at` del mes en la zona de la casa). La última marca de una tarea es la de `done_at` más reciente.

**Para E8 (recordatorios):** `chores.DueToday(app, householdID, now)` devuelve las veces pendientes de hoy o atrasadas de las tareas activas, con a quién le tocan.

## Actividad (D10)

En la misma transacción que la tarea, `module_id = "chores"`:

| Acción | Cuándo | Resumen |
|---|---|---|
| `task_created` | crear una tarea | «Ha añadido una tarea» |

Sin título. Editar, borrar, marcar, saltar, posponer y deshacer no dejan evento (quedan en el historial del módulo).

## Web

Módulo `web/src/modules/chores/` (manifiesto en `module.ts`, registrado en `web/src/modules/index.ts`): nombre «Tareas», icono 🧹, ruta `/h/{casa}/chores`, widget del panel y lugar 30 en la navegación. Sin modo sin conexión (D11): con la red caída se ve el aviso «Sin conexión» con «Reintentar». La web **nunca calcula repeticiones ni turnos**: todo sale de la agenda del servidor; solo calcula «hoy» y los meses del historial en la zona de la casa (`days.ts`) y el resumen de la repetición en lenguaje natural del formulario (`repeat.ts`).

Pantalla **Tareas**, con «Nueva tarea» siempre arriba y dos grupos de botones:

- **Hoy** (D8): atrasadas arriba («Atrasada · desde el jueves»), luego las de hoy. Cada vez pendiente tiene «Hecho» y «⋯» (posponer o saltar).
- **Semana**: los 7 días de la agenda con las veces previstas y a quién le tocarían por turnos; solo la pendiente se puede marcar. Días sin nada: «Nada previsto».
- **Por persona**: cada miembro con su avatar (color) **y su nombre**, cuántas le tocan esta semana; antiguos miembros aparte y «Para cualquiera» al final.
- **Todas las tareas**: incluidas las pausadas («En pausa»), con su repetición y a quién le toca; tocar una la abre para editarla o borrarla; «Pausar» / «Reanudar» (D12).
- **Historial**: por mes en la zona de la casa (‹ ›), filtros por persona y por tarea; «Hecha/Saltada por X · le tocaba a Y», cuándo se marcó y qué vez era. «Deshacer» solo en la última marca de cada tarea (D13); en un mes pasado no sale si la tarea tiene marcas posteriores.

A quién le toca: **«Te toca a ti»** si es la persona que mira, **«Le toca a {nombre}»** para los demás (con su avatar), «Cualquiera» o «Antiguo miembro». Igual en la página y en el widget.

Tras «Hecho» o «Saltar», un aviso (`aria-live`) dice qué ha pasado con «Deshacer». Un 409 (doble toque, otra persona se adelantó) o un 404 se explican en línea y refrescan la lista.

Menú de una vez (hoja inferior, D6): «Posponer a mañana» (el día siguiente a la vez o a hoy, el posterior), «Otro día» con fecha (el servidor comprueba el máximo y su error se ve en la hoja) y «Saltar esta vez», con la explicación de que la próxima le sigue tocando a la misma persona.

Formulario de tarea (hoja inferior): título, icono opcional, «Se repite» (cada cuántos días / días de la semana / día del mes, con el resumen en lenguaje natural y aviso de «el último día» para 29–31), «Primera vez» (hoy en la zona de la casa; solo al crear; al editar se ve la próxima vez y que se recalcula si cambia la repetición), «¿A quién le toca?» (una persona / por turnos / cualquiera). Por turnos: quién participa (casillas) y el orden con subir/bajar accesibles. Avisa si alguien de la tarea ya no está en la casa. Borrar pide confirmación y dice cuántas veces anotadas se borran con ella; sugiere pausarla.

Widget (D9): «Quedan N para hoy (M atrasadas).», hasta 3 veces pendientes (primero las tuyas) con «Hecho» directo y «Deshacer», y «Ver tareas».

| Estado | Hoy / Semana / Por persona | Todas las tareas | Historial | Widget |
|---|---|---|---|---|
| Carga | esqueleto «Cargando tareas…» | «Cargando tareas…» | «Cargando historial…» | esqueleto |
| Vacío | sin tareas: «Aún no hay tareas» con «Crear la primera»; con tareas: «No hay tareas para hoy» | «Aún no hay tareas» con «Crear la primera» | «Nada anotado en {mes}»; con filtros, «Nada con estos filtros» con «Quitar filtros» | «Nada pendiente hoy.» |
| Error esperado (sin conexión, 403) | aviso con «Reintentar» | aviso con «Reintentar» | aviso con «Reintentar» | aviso con «Reintentar» |
| Error inesperado | `ErrorBoundary` | `ErrorBoundary` | `ErrorBoundary` | `ErrorBoundary` del widget |

Todo lo del módulo vive en la caché bajo su casa y la página se reinicia al cambiar de casa (vista, aviso y hojas no pasan de una a otra). Crear una tarea refresca la actividad. Diseño a 375 px con objetivos táctiles de 44 px o más; los títulos largos y los nombres largos se parten en varias líneas.

## Push

Aviso «Tareas de hoy» (E8, #141), tipo `chores.today`, activado por defecto (cada persona lo apaga en «Avisos»). Solo a través del núcleo `notify` (`server/internal/modules/chores/push.go`).

- **Cuándo:** tarea `choresToday` del cron cada minuto. Para cada casa con el módulo activo cuya hora local esté **entre las 09:00 y las 12:00** se llama a `DueToday`; lo que no salga a las 09:00 (servidor caído) se recupera hasta las 12:00 (D6). La hora local sale de la zona de la casa y cubre los cambios de hora.
- **Para quién y qué (D8):** un resumen por miembro con lo suyo (tarea fija o su turno), lo de «cualquiera» y lo atrasado de ambos. Quien no tiene nada no recibe aviso.
- **Idempotencia:** clave `today:<casa>:<fecha local>`: uno por persona, casa y día.
- **Texto** (análisis §6, D10): título «Casa Pérez · Tareas de hoy»; cuerpo «Hoy te tocan 3 tareas: Fregar, Basura y 1 más (1 atrasada)» o «Hoy te toca 1 tarea: Barrer». Abre `/h/<casa>/chores`. Caduca a las 23:59 locales; `Topic` y `Tag` `chores-<casa>`.

## Pruebas

**Servidor** (`server/internal/modules/chores/*_test.go`):

- **Aislamiento** (`coretest.AssertIsolation`) de `chores_tasks` y `chores_completions` (esta en modo solo lectura): listar, ver, crear, editar, borrar y mover entre casas, con el caso trampa de un usuario de dos casas.
- Módulo desactivado (API genérica y rutas) y datos intactos al reactivar; rutas con 401/403/404; agenda con tareas en dos casas.
- Personas que no son miembros en `assignee`/`rotation`; validaciones; autoría; `due_on`/`turn` no modificables por el cliente; actividad sin título; salida de un miembro.
- Repetición (tablas en Europe/Madrid y Australia/Sydney): cada N días tarde y por adelantado, días de la semana atrasada y adelantada, mensual 31 en febrero (bisiesto y no) y abril, cambios de hora de marzo y octubre, 23:59 y 00:01 locales.
- Turnos deterministas, saltar, posponer, deshacer (solo la última), atrasadas sin acumular y doble marca (secuencial y concurrente: una sola entrada y 409).

**Web** (`web/src/modules/chores/*.test.ts(x)`, Vitest): días y meses en la zona de la casa (distinta de la del navegador) y etiquetas; resumen y validación de la repetición; estados de carga, vacío, error (sin conexión, 403, inesperado al `ErrorBoundary`) y datos de cada vista y del widget; «Te toca a ti» / «Le toca a {nombre}»; hecho, deshacer, saltar, posponer y doble marca (409); Semana y Por persona; alta por turnos con orden, mensual 31, edición con antiguos miembros; pausar, borrar con recuento; historial con «Deshacer» solo en la última; cambio de casa.

**De punta a punta** (`web/e2e/chores.spec.ts`, Playwright a 375 px con dos miembros de una casa y una persona de otra): A crea una tarea diaria por turnos entre B y A; B la ve en «Hoy», la marca y el turno pasa a A (agenda: A, B, A… los días siguientes); aparece en el historial; deshacer la devuelve a hoy y a B; saltar mantiene a B; posponer la mueve a mañana sin anotarla; el widget del panel muestra las de hoy y permite «Hecho»; quien es de otra casa no ve ni abre nada (pantalla y API: listar, ver, crear, editar, borrar, agenda y acciones) y con el módulo desactivado no hay pantalla, widget ni API, y las tareas y el historial vuelven al reactivarlo.

## Fuera de alcance

Puntos y marcador, tareas sueltas de una vez, avisos push distintos del resumen de la mañana, modo sin conexión, subtareas, fotos de «hecho», estadísticas de reparto, «cada N semanas» y «último viernes del mes».
