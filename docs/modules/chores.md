# Tareas de la casa (`chores`)

> **Borrador (fase 1, servidor).** Se completa con la web en la fase 2 (#98) y se cierra en la fase 3 (#99).

Tareas domésticas **que se repiten** (cada N días, ciertos días de la semana o un día al mes), asignadas a una persona fija, por turnos o a cualquiera, con historial de quién hizo qué y cuándo. **Sin puntos, sin marcador, sin tareas sueltas de una vez, sin push ni modo sin conexión.** Sin dependencias. Código en `server/internal/modules/chores/`. Épica #7 (E5): servidor #97. Decisiones D1–D13 de #7, todas según la recomendación (gate 2, 30/11/2026):

| | Decisión |
|---|---|
| D1 | Repetición: cada N días (1–365), días de la semana (uno o varios) o mensual un día (1–31; si el mes no lo tiene, el último). Primera vez: hoy por defecto. |
| D2 | La siguiente vez: cada N días cuenta **desde el día en que se hace**; días de la semana y mensual siguen el calendario (el primer día que toque después de la vez hecha y de hoy). |
| D3 | Las atrasadas no se acumulan: una sola vez pendiente por tarea. |
| D4 | Cualquier miembro crea, edita y borra. |
| D5 | Cualquiera puede marcar la tarea de otro; el turno avanza desde a quien le tocaba. |
| D6 | Saltar (cuenta como hecha para la fecha, misma persona la próxima vez) y posponer (hasta la vez siguiente como máximo). |
| D7 | Turnos entre las personas elegidas, en orden; quien sale de la casa sale de los turnos (no vuelve solo si regresa); persona fija que sale o turnos vacíos → «Cualquiera». |
| D8 | Vistas Hoy / Semana / Por persona sobre la agenda (web, fase 2). |
| D9 | Widget «Tareas de hoy» (web, fase 2). |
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

Como máximo **200 tareas por casa** (incluidas las pausadas): crear la 201 responde 400 «Esta casa ya tiene el máximo de 200 tareas.».
| `created_by` / `updated_by` | relación a `users` | las pone el servidor; `created_by` es inmutable |
| `created` / `updated` | fecha | automáticas |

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

## Pruebas

**Servidor** (`server/internal/modules/chores/*_test.go`):

- **Aislamiento** (`coretest.AssertIsolation`) de `chores_tasks` y `chores_completions` (esta en modo solo lectura): listar, ver, crear, editar, borrar y mover entre casas, con el caso trampa de un usuario de dos casas.
- Módulo desactivado (API genérica y rutas) y datos intactos al reactivar; rutas con 401/403/404; agenda con tareas en dos casas.
- Personas que no son miembros en `assignee`/`rotation`; validaciones; autoría; `due_on`/`turn` no modificables por el cliente; actividad sin título; salida de un miembro.
- Repetición (tablas en Europe/Madrid y Australia/Sydney): cada N días tarde y por adelantado, días de la semana atrasada y adelantada, mensual 31 en febrero (bisiesto y no) y abril, cambios de hora de marzo y octubre, 23:59 y 00:01 locales.
- Turnos deterministas, saltar, posponer, deshacer (solo la última), atrasadas sin acumular y doble marca (secuencial y concurrente: una sola entrada y 409).

## Fuera de alcance

Puntos y marcador, tareas sueltas de una vez, recordatorios push (E8), modo sin conexión, subtareas, fotos de «hecho», estadísticas de reparto, «cada N semanas» y «último viernes del mes».
