# Calendario (`calendar`)

Calendario compartido de la casa: citas, cumpleaños, viajes, colegio y planes, **de una vez o que se repiten** (cada día, semana, mes o año), con quién va, lugar, notas, color y recordatorio. Todos los eventos son de toda la casa (sin eventos privados) y cualquier miembro crea, edita y borra cualquiera. **Sin integraciones (ICS, Google, Apple) ni cumpleaños automáticos.** Avisos push de evento nuevo y de recordatorio desde E8 (#141). Sin dependencias. Código en `server/internal/modules/calendar/` (servidor) y `web/src/modules/calendar/` (web). Construido en la épica #131: servidor #132, web #133, solo lectura sin conexión, e2e y documentación #134. Decisiones de #131 aprobadas en el gate 2 (01/12/2026), todas según la recomendación:

| | Decisión |
|---|---|
| D1 | Repetición como **serie + excepciones**, expandida en el servidor para un rango. Ni una fila por aparición ni RRULE completa. La web nunca calcula repeticiones. |
| D2 | Mensual 29, 30 o 31: en los meses sin ese día, **el último**. Anual 29 de febrero: el 28 en los años no bisiestos (como `chores`). |
| D3 | Color: paleta fija de 8 colores por evento (azul por defecto); el color de cada persona ya está en su avatar. Sin etiquetas con nombre. |
| D4 | Recordatorio: «Sin recordatorio», «10 minutos antes», «1 hora antes», «El día antes»; en todo el día solo «Sin recordatorio» y «El día antes». Se envía como aviso push desde E8 (ver «Push»). |
| D5 | «Todos los días» cambia también las apariciones pasadas (no hay «este y los siguientes» en v1). |
| D6 | Quien sale de la casa sigue en los eventos ya creados como «Antiguo miembro»; no se le puede añadir de nuevo. Sin hook sobre `memberships`. |
| D7 | Sin deshacer el borrado; borrar pide confirmación. |
| D8 | Sin conexión: copia en el dispositivo (Dexie) de lo ya visto, **solo lectura**; abrir la app en frío sin red depende de #84. |
| D9 | Límites: 2000 eventos por casa, rango de 1 a 62 días, duración máxima de 31 días, años 1900–2100; la semana empieza en lunes. |

## Datos

Las dos colecciones llevan `household` (relación obligatoria, `cascadeDelete`) e índices que empiezan por `household`.

**Tiempo.** Los eventos con hora guardan `start`/`end` como instantes en UTC. Los de **todo el día** guardan el primer y el último día (incluido) como **las 12:00 de ese día en la zona horaria de la casa, en UTC** (como `chores` y `expenses`): el mediodía nunca cambia de día con el cambio de hora. Varios días seguidos = un viaje (del 3 al 7). «Hoy», los días del mes y la agenda usan la `timezone` de la casa, no la del navegador. Si la casa cambia de zona, los eventos con hora conservan su instante y los de todo el día su día.

**`calendar_events`** — cada evento o serie.

| Campo | Tipo | Notas |
|---|---|---|
| `household` | relación | obligatoria, inmutable |
| `title` | texto | 1–100 caracteres (sin espacios alrededor), sin caracteres de control |
| `all_day` | bool | |
| `start` / `end` | fecha (UTC) | `end ≥ start`; con `all_day`, mediodía local (se acepta `"YYYY-MM-DD"`); como mucho 31 días; años 1900–2100 |
| `repeat` | `none` / `daily` / `weekly` / `monthly` / `yearly` | obligatorio; semanal = el día de la semana del inicio, mensual = el día del mes del inicio |
| `repeat_until` | fecha | opcional, día de la casa (incluido) a mediodía local; no anterior al primer día; vacío con `none` |
| `members` | relación múltiple a `users` | 0–20; las personas **añadidas** deben ser miembros de la casa. Vacío = «Toda la casa» |
| `location` | texto | ≤ 200, texto plano (nunca se buscan mapas ni enlaces) |
| `notes` | texto | ≤ 2000, texto plano |
| `color` | `blue` / `green` / `orange` / `red` / `purple` / `teal` / `pink` / `gray` | por defecto `blue` (D3) |
| `reminder` | `none` / `10m` / `1h` / `1d` | solo `none` o `1d` con `all_day` (D4) |
| `created_by` / `updated_by` | relación a `users` | las pone el servidor; `created_by` es inmutable |
| `created` / `updated` | fecha | automáticas |

Como máximo **2000 eventos por casa** (una serie cuenta como uno): crear el 2001 responde 400 «Esta casa ya tiene el máximo de 2000 eventos.».

**`calendar_exceptions`** — apariciones de una serie cambiadas o borradas una a una («Solo este día»). Solo lectura por la API de registros.

| Campo | Tipo | Notas |
|---|---|---|
| `household` | relación | la del evento |
| `event` | relación a `calendar_events` | obligatoria, `cascadeDelete`; siempre un evento de su casa |
| `occurrence_day` | texto `YYYY-MM-DD` | día original de la aparición (su clave); único por evento |
| `kind` | `cancelled` / `modified` | borrada o cambiada |
| `title`, `all_day`, `start`, `end`, `members`, `location`, `notes`, `color`, `reminder` | como en el evento | solo con `modified`: copia completa de esa aparición (puede moverse a otro día u hora); mismas validaciones |
| `updated_by` | relación a `users` | la pone el servidor |

Como mucho **500 excepciones por serie**: la 501 responde 400 «Este evento ya tiene el máximo de 500 días cambiados o borrados.».

## Permisos

Todas las reglas parten de `rules.ModuleMember("household", "calendar")`: miembro de la casa **y** módulo activo. Con el módulo desactivado nadie lee ni cambia nada (ni por `/api/collections` ni por `/api/m`), pero los datos se conservan y vuelven al reactivarlo. Owner y admin no tienen permisos extra.

| Colección | Leer (API y realtime) | Escribir por la API de registros |
|---|---|---|
| `calendar_events` | miembros | **cualquier miembro** crea, edita y borra; `household` y `created_by` inmutables (tampoco a otra casa del mismo usuario); `created_by`/`updated_by` del cuerpo se ignoran |
| `calendar_exceptions` | miembros | nadie (create/update/delete `null`); solo las rutas del módulo |

Hooks del modelo (en cualquier escritura): validaciones, todo el día a mediodía local, coherencia de `repeat`/`repeat_until`, miembros añadidos de la casa, autoría y tope de eventos. Al **editar una serie** («Todos los días»), en la misma transacción:

- si solo cambian campos que no son de tiempo (título, lugar, notas, color, personas, recordatorio), se guardan en la serie **y se copian a sus excepciones `modified`**; las `cancelled` se mantienen;
- si cambia el tiempo (todo el día, inicio, fin, repetición o «hasta»), **se borran todas sus excepciones** (la web avisa antes: «Se perderán los cambios hechos a N días sueltos»).

Borrar una serie borra sus excepciones (cascada).

Errores (400, en español), p. ej.: «El título es obligatorio.» · «El color no es válido.» · «El recordatorio no es válido.» · «En un evento de todo el día solo se puede avisar el día antes.» · «Como máximo 20 personas por evento.» · «Cada persona debe ser miembro de la casa.» · «Indica cuándo empieza el evento.» · «El final no puede ser anterior al inicio.» · «Un evento no puede durar más de 31 días.» · «Elige si el evento se repite.» · «La repetición no es válida.» · «La repetición no puede terminar antes del primer día.» · «La fecha debe estar entre los años 1900 y 2100.»

## Repetición (D1, D2, D5)

- Cada aparición se identifica por su **día original en la zona de la casa** (`YYYY-MM-DD`): como mucho una por serie y día, y la clave no cambia con el cambio de hora ni si la casa cambia de zona.
- **Hora local de pared:** una cita semanal a las 9:00 sigue a las 9:00 tras el cambio de hora, con la misma duración real. Una hora local que no existe (salto de primavera, 02:30) se adelanta lo que dura el salto (03:30); una hora ambigua (otoño, 02:30 dos veces) es la primera.
- **Fin de mes:** mensual el 31 → 28 o 29 de febrero, 30 de abril…; el mes siguiente vuelve al día elegido. Anual el 29 de febrero → el 28 en los años no bisiestos.
- **`repeat_until`** incluye ese día.
- **Varios días:** una aparición que cubre varios días sale en cada uno (`days`), también si empieza antes del rango pedido.
- **Coste:** expandir una serie antigua (un cumpleaños desde 1958, una diaria de hace 10 años) salta directamente al rango; no recorre las apariciones anteriores.
- **«Solo este día»** (editar o borrar) crea o actualiza la excepción de ese día; una aparición movida sale en su nuevo día aunque el original esté fuera del rango. **«Todos los días»** edita la serie (ver Permisos) y afecta también al pasado (D5).

## API

Rutas propias bajo `/api/m/calendar/households/{householdId}` (`modules.Routes`): sin sesión → 401; sin membership o módulo desactivado → 403; límite de peticiones del núcleo. Un evento de otra casa → 404 «El evento no existe.». Solo devuelven datos de la casa de la ruta.

| Método y ruta | Cuerpo / parámetros | Respuesta |
|---|---|---|
| `GET /occurrences` | `from`, `to` (`YYYY-MM-DD`, ambos incluidos; de 1 a 62 días; `from` entre hoy − 5 años y hoy + 5 años) | `{ from, to, today, timezone, truncated, items: [Occurrence] }` |
| `PUT /events/{eventId}/occurrences/{day}` | campos editables de esa aparición («Solo este día») | `{ exception }` |
| `DELETE /events/{eventId}/occurrences/{day}` | — | 204; crea la excepción `cancelled` (o convierte la `modified`) |

`Occurrence`: `event`, `day` (clave original), `start`, `end`, `all_day`, `title`, `color`, `members`, `location`, `has_notes`, `reminder`, `recurring`, `exception` (id de la `modified` o vacío), `days` (días locales que cubre). Las notas no van en la lista: el detalle las lee del evento (o de su excepción). Orden: día, todo el día primero, inicio, título, id. Como mucho **1500 apariciones** por respuesta (`truncated: true` si hay más; la web lo avisa).

Errores: 400 «El periodo no es válido.» (formato, o `from` a más de 5 años de hoy), «El periodo debe ser de 1 a 62 días.»; en «Solo este día», 400 «El día no es válido.» (formato, o a más de 5 años de hoy), «Este evento no se repite.», «Ese día no es una aparición del evento.», el tope de 500 excepciones; 404 «Ese día del evento se ha borrado.» al editar un día ya borrado.

Crear, editar «Todos los días», borrar «Todos los días» y leer el detalle (con las notas) van por la API de registros (`/api/collections/calendar_events/records` y `/api/collections/calendar_exceptions/records`), con los hooks de arriba.

**Para E8 (recordatorios):** `calendar.Upcoming(app, householdID, from, to)` devuelve las apariciones con su `reminder` y destinatarios (las personas del evento que sigan siendo miembros o, si no hay ninguna, toda la casa).

### `calendar.Service` (para otros módulos, #158)

Lo pueden usar los módulos que declaren `calendar` como dependencia (obligatoria u opcional). Crear desde la web y desde el servicio comparten el mismo camino (`insertEvent` en `hooks.go`; la validación es el hook `validateEvent`).

```go
svc := calendar.NewService()
ids, err := svc.CreateEvents(app, calendar.CreateEventsInput{
    HouseholdID: h, ActorID: userID,
    Events: []calendar.NewEvent{{
        Title: "Dentista", StartDay: "2026-12-08", StartTime: "17:00", EndTime: "18:00", // hora local de la casa
        Members: []string{userID}, Repeat: calendar.RepeatNone, Notes: "",
    }, {
        Title: "Excursión", AllDay: true, StartDay: "2026-12-12", EndDay: "2026-12-13",
    }},
}) // → ids en orden, error
err = svc.ValidateEvents(app, in) // mismas comprobaciones, no guarda nada
```

- `NewEvent`: `Title`; `AllDay`; `StartDay` (`YYYY-MM-DD`, obligatorio); `StartTime` (`HH:MM`, obligatorio salvo todo el día, que no lleva hora); `EndDay` (`""` = el de inicio) y `EndTime` (`""` = sin fin; `EndDay` sin `EndTime` en uno con hora → 400); `Members` (ids de miembros; vacío = toda la casa); `Repeat` (`""` = `none`) y `RepeatUntil` (`YYYY-MM-DD`, solo si se repite); `Notes`. Color y recordatorio: los de por defecto (azul, sin aviso).
- Las horas se leen en la **zona de la casa** ese día (cambios de hora como en la web: una hora inexistente avanza el salto) y se guardan en UTC; los de todo el día, a las 12:00 locales.
- El evento es **igual que uno creado a mano**: mismas validaciones y normalización, `created_by`/`updated_by` = actor, tope de 2000 eventos, actividad `event_created` y aviso push `calendar.event_created` (a las personas implicadas o a la casa, nunca al actor).
- Todo o nada, en una transacción; se le puede pasar la app de una transacción del llamante. Como mucho `calendar.MaxCreateEvents` (50) por llamada.
- Errores `*router.ApiError` en español: 403 si el actor no existe, no es miembro (también admin de plataforma sin membership o casa inexistente) o el módulo está desactivado; 400 con «Evento N: …» si un evento no es válido (fecha u hora con formato incorrecto, personas que no son miembros de la casa, etc.), «No hay eventos que crear.», tope de la casa o de la llamada.

Pruebas en `server/internal/modules/calendar/create_service_test.go` (igual que a mano, horas locales con cambio de hora, validación, aislamiento entre casas, todo o nada, tope y push).

## Actividad

En la misma transacción que el evento, `module_id = "calendar"`:

| Acción | Cuándo | Resumen |
|---|---|---|
| `event_created` | crear un evento | «Ha añadido un evento» |

Sin título (criterio de `chores`). Editar, borrar y «Solo este día» no dejan evento.

## Web

Módulo `web/src/modules/calendar/` (manifiesto en `module.ts`, registrado en `web/src/modules/index.ts`): nombre «Calendario», icono 📅, ruta `/h/{casa}/calendar`, widget del panel y lugar 50 en la navegación. La web **nunca calcula repeticiones**: todo sale de `GET /occurrences`; solo calcula «hoy», la cuadrícula del mes en la zona de la casa (`days.ts`) y el resumen en lenguaje natural de la repetición (`repeat.ts`).

- **Mes:** cuadrícula de 6 semanas desde el lunes, «‹ ›» y «Hoy»; hasta 3 puntos de color por día y «+N», con texto accesible («3 eventos»), nunca solo color; el día elegido con su lista debajo.
- **Agenda:** los próximos 60 días agrupados por día («Hoy», «Mañana», «sáb 6 dic»), con «Ver más».
- **Nuevo / editar (hoja inferior):** título, «Todo el día», inicio y fin (fin = inicio + 1 h por defecto), «Se repite» con resumen («Cada semana, los jueves») y aviso de «el último día» para 29–31, «Repetir hasta» opcional, quién (casillas con avatar y nombre; nadie = toda la casa), lugar, notas, color y recordatorio.
- **Detalle (hoja inferior):** cuándo, repetición, quién («Tú», nombre con avatar, «Antiguo miembro», «Toda la casa»), lugar, notas, recordatorio y color; «Editar» y «Borrar». En una serie, «Solo este día» / «Todos los días», con el aviso de los días sueltos que se pierden si cambia el tiempo. Borrar pide confirmación (D7).
- **Widget:** lo que queda de hoy y mañana (máx. 3, todo el día primero) con hora, título y color; «Añadir evento» y «Ver calendario».

| Estado | Mes / Agenda | Detalle | Widget |
|---|---|---|---|
| Carga | esqueleto «Cargando calendario…» | «Cargando evento…» | esqueleto |
| Vacío | Mes: «Nada este día»; Agenda: «No hay nada previsto» con «Añadir evento» | — | «Nada hoy ni mañana.» |
| Error esperado (sin conexión y sin copia, 403, 404, 400) | aviso con «Reintentar» | «Este evento ya no existe.» | aviso con «Reintentar» |
| Sin conexión con copia | lo ya visto, «Sin conexión · solo lectura» y «Datos de hace X»; crear, editar y borrar desactivados | igual | igual |
| Error inesperado | `ErrorBoundary` | `ErrorBoundary` | `ErrorBoundary` del widget |

Todo lo del módulo vive en la caché bajo su casa y la página se reinicia al cambiar de casa. Crear un evento refresca la actividad. Sin tiempo real en v1: se refresca al volver a la pantalla y tras cada cambio propio. Diseño a 375 px con objetivos táctiles de 44 px o más; título, lugar y notas siempre como texto.

## Sin conexión (D8)

Solo lectura, **sin cola de cambios** (`offline.ts`):

- Una base IndexedDB (Dexie) **por usuario y casa**, `hub-calendar-<usuario>-<casa>` (mismo patrón que `shopping`, sin dependencias nuevas), con las respuestas de `/occurrences` ya vistas (por rango) y los detalles abiertos (evento y excepción).
- **Con red** se muestra el servidor y se refresca la copia. **Sin red** (la petición no llega al servidor) se lee la copia: el rango exacto o, si no, la parte de un rango guardado que lo cubre (el widget sale del mes ya visto). Un error del servidor (400, 404, 5xx) nunca lee la copia.
- **Poda:** al guardar, se borran los rangos fuera de hoy ± 3 meses (92 días; los más lejanos no se guardan) y los detalles que ya no salen en ningún rango guardado.
- **Solo lectura:** sin red (o si la última petición de la casa no llegó al servidor) se ve «Sin conexión · solo lectura» con «Datos de hace X» («un momento», minutos, horas o días) y «Nuevo evento», «Añadir evento», «Editar», «Borrar» y «Guardar» quedan desactivados con su explicación. Al volver la red se pide de nuevo al servidor y se quita el aviso.
- **Borrado:** al cerrar sesión el núcleo borra todo IndexedDB; además, el módulo borra las bases del usuario anterior al cambiar la sesión (donde `indexedDB.databases()` no existe). Un 403 borra la base de esa casa; un 404 de un detalle borra su copia.
- **Limitación aceptada:** la limpieza por cambio de usuario se registra al cargar el módulo; si el usuario cambia antes de abrir el calendario y el navegador no tiene `indexedDB.databases()`, las bases del usuario anterior quedan hasta el siguiente cierre de sesión (su nombre incluye el usuario, así que nadie más las lee). Una respuesta que llega tras cerrar o cambiar la sesión no se guarda.
- El service worker **no** cachea `/api` (sin caché en tiempo de ejecución en `web/src/sw.ts`): la copia solo existe en la base del módulo.
- **Límite:** abrir la app **en frío** sin red muestra el «Sin conexión» del núcleo hasta #84; con la app abierta, perder la red mantiene el calendario visible.

## Push

Avisos push (E8, #141) solo a través del núcleo `notify` (`server/internal/modules/calendar/push.go`). Cada persona puede apagar cada tipo en «Avisos»; si el módulo se desactiva en la casa, no se envía nada.

| Tipo | Interruptor | Por defecto | Cuándo | Para quién |
|---|---|---|---|---|
| `calendar.event_created` | «Eventos nuevos» | sí | Al crear un evento (la serie; editar o «solo este» no avisa). Un evento de una vez que ya terminó no se anuncia. | Las personas del evento o, si no hay ninguna, toda la casa; **nunca quien lo crea**. |
| `calendar.reminder` | «Recordatorios de eventos» | sí | `10m` y `1h`: 10 min / 1 h antes del inicio. `1d`: a la misma hora local del día antes (23 o 25 h antes si cambia la hora). Todo el día con `1d`: **a las 20:00 locales del día antes** (D7). | Los destinatarios de `calendar.Upcoming`: las personas del evento que sigan en la casa o toda la casa (quien lo creó incluido si va). |

- **Planificador:** tarea `calendarReminders` del cron cada minuto: para cada casa con el módulo activo, `Upcoming(ahora, ahora + 26 h)`. Se publica si la hora del aviso cae en `(ahora − 15 min, ahora]` (tras una caída, como mucho 15 min tarde; D6), la aparición aún no ha empezado y la hora del aviso **no es anterior al último cambio** del evento o de su aparición editada (un evento creado 5 min antes de empezar no manda el de 10 min).
- **Idempotencia:** clave `reminder:<evento>:<día>:<inicio UTC>:<recordatorio>` (y `event:<id>` para el nuevo evento). Si se mueve el evento cambia el inicio y el recordatorio se arma otra vez; una aparición cancelada no aparece en `Upcoming` y no avisa; una aparición movida avisa a su hora nueva.
- **Texto en la pantalla de bloqueo** (análisis §6, D10): título «Casa Pérez · Nuevo evento» / «Casa Pérez · Recordatorio»; cuerpo «Cena · jue 4 dic, 18:00», «Cena · hoy, 18:00», «Excursión · mañana (todo el día)», en la zona horaria de la casa. **Nunca lugar ni notas.** Abre `/h/<casa>/calendar`.
- **Caducidad:** el evento nuevo, 24 h; el recordatorio, al empezar la aparición (urgencia alta).

## Pruebas

**Servidor** (`server/internal/modules/calendar/*_test.go`):

- **Aislamiento** (`coretest.AssertIsolation`) de `calendar_events` y `calendar_exceptions` (esta en modo solo lectura): listar, ver, crear, editar, borrar y mover entre casas, con el caso trampa de un usuario de dos casas; rutas con 401/403/404 y sin datos de otra casa.
- Módulo desactivado (API de registros y rutas) y datos intactos al reactivar.
- Repetición con tablas en Europe/Madrid y Australia/Sydney: diaria, semanal, mensual 31 (febrero bisiesto y no, abril), anual 29 de febrero, `repeat_until`, cambios de hora de marzo y octubre (hora inexistente y ambigua), eventos de varios días que cruzan el rango y series de hace décadas sin coste lineal.
- «Solo este día» (editar, mover, borrar, tope de 500), «Todos los días» con y sin cambio de tiempo, borrar la serie; validaciones con mensajes en español, `household`/`created_by` inmutables, personas de otra casa, tope de 2000 eventos, rango de 1 a 62 días y ± 5 años, tope de apariciones; actividad sin título solo al crear.

**Web** (`web/src/modules/calendar/*.test.ts(x)`, Vitest): días, cuadrícula y etiquetas en la zona de la casa (distinta de la del navegador); resumen de la repetición; estados de carga, vacío, error (sin conexión, 403, inesperado al `ErrorBoundary`) y datos de Mes, Agenda, detalle y widget; editor (todo el día, repetición, personas, recordatorio), «Solo este día» / «Todos los días» con el aviso de días perdidos, borrar; «Tú» / nombre / «Antiguo miembro» / «Toda la casa»; cambio de casa. Sin conexión (`offline.test.ts`, `offline-ui.test.tsx` con `fake-indexeddb`): nombre de la base, rangos y detalles guardados y leídos, rango contenido en otro, poda a ± 3 meses, «Datos de hace X», solo los fallos de red leen la copia, 403 y cierre de sesión borran la base, y Mes, Agenda, detalle y widget en solo lectura con los botones desactivados.

**De punta a punta** (`web/e2e/calendar.spec.ts`, Playwright a 375 px con dos miembros de una casa y una persona de otra): A crea un evento semanal de todo el día para B y lo ve en el mes, la agenda (9 apariciones en 60 días) y el widget; B cambia «Solo este día» (solo cambia esa aparición), luego «Todos los días» (el lugar de toda la serie) y borra una aparición; sin red (`context.setOffline(true)`) con la app abierta, Mes, Agenda, detalle y widget se leen de la copia con «Sin conexión · solo lectura» y sin poder crear, editar ni borrar, y al volver la red desaparece el aviso; quien es de otra casa no ve ni toca nada (pantalla y API: listar, ver, crear, editar, borrar, apariciones y «Solo este día»); con el módulo desactivado no hay pantalla, widget ni API, y los eventos vuelven al reactivarlo.

## Fuera de alcance

Recordatorios push (E8), «este y los siguientes», comentarios o chat por evento, confirmar asistencia, adjuntos y fotos, sincronización con Google/Apple (ICS), cumpleaños automáticos desde el perfil, varios calendarios por casa, eventos privados, tiempo real y crear o editar sin conexión.
