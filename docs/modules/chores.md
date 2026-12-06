# Tareas de la casa (`chores`)

Tareas domésticas **que se repiten** (cada N días, ciertos días de la semana o un día al mes) o **de una vez, con fecha o sin ella** (#150, #173), asignadas a una o varias personas concretas, por turnos o a cualquiera, con historial de quién hizo qué y cuándo. **Sin puntos, sin marcador ni modo sin conexión.** Aviso push «Tareas de hoy» desde E8 (#141) y aviso semanal «Tareas sin fecha» (#151). Sin dependencias. Código en `server/internal/modules/chores/` (servidor) y `web/src/modules/chores/` (web). Construido en la épica #7 (E5): servidor #97, web #98, e2e y documentación #99. Decisiones D1–D13 de #7, todas según la recomendación (gate 2, 30/11/2026):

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

Tareas sin fecha y varias personas (#150; servidor #151, web #152). Decisiones D1–D7 de #150, todas según la recomendación (gate 2, 02/12/2026):

| | Decisión |
|---|---|
| #150 D1 | Sin turnos en tareas sin fecha: personas concretas o «cualquiera». |
| #150 D2 | Aviso semanal de las sin fecha pendientes: lunes a las 10:00 hora de la casa, con recuperación hasta las 13:00. |
| #150 D3 | Las sin fecha no salen en el resumen diario de las 9:00. |
| #150 D4 | Sin saltar ni posponer en tareas sin fecha. |
| #150 D5 | Hecha: sale de las listas y del widget, sigue en el historial (se puede deshacer) y no cuenta para el máximo de 200. |
| #150 D6 | «Hoy»: bloque «Sin fecha»; no salen en «Semana»; en «Por persona», cifra aparte; widget: «Y N sin fecha». |
| #150 D7 | Al editar se puede cambiar de repetitiva a sin fecha (se quita la fecha) y al revés (empieza hoy). |

Tareas de una vez con fecha opcional (#173, decisión del propietario 06/12/2026): una tarea `once` puede llevar `due_on` (hoy … un año vista); sin ella sigue siendo «sin fecha» como en #150. Con fecha sale en la agenda en su día (atrasada si pasa, como una vez de una repetitiva) y en el resumen de las 9:00, no en el bloque ni en el aviso semanal de las sin fecha; «Hecho» la deja hecha (D5 igual), se puede posponer pero no saltar, y nunca va por turnos.

## Datos

Las dos colecciones llevan `household` (relación obligatoria, `cascadeDelete`) e índices que empiezan por `household`.

**Días de la casa.** Una «vez» es un día del calendario de la casa. Se guarda como **las 12:00 de ese día en la zona horaria de la casa, en UTC** (como las fechas de `expenses`): el mediodía nunca cambia de día con el cambio de hora. Para leerla se convierte a la zona de la casa. Si la casa cambia de zona horaria, los días se recalculan al leer; lo guardado no cambia.

**`chores_tasks`** — cada tarea.

| Campo | Tipo | Notas |
|---|---|---|
| `title` | texto | 1–60 caracteres (sin espacios alrededor), sin caracteres de control |
| `icon` | texto | emoji opcional, máx. 16 caracteres |
| `repeat` | `every_days` / `weekdays` / `monthly` / `once` | obligatorio; `once` = «una vez», con fecha o sin ella (#173) |
| `interval_days` | entero | 1–365 con `every_days`; 0 en los demás tipos |
| `weekdays` | lista de `mon`…`sun` | al menos uno con `weekdays` (se guarda en orden de lunes a domingo); vacío en los demás |
| `month_day` | entero | 1–31 con `monthly`; 0 en los demás |
| `due_on` | fecha | la vez pendiente (ver «Días de la casa»); con `once`, el día de la tarea o vacía (sin fecha, #173). En las repetitivas **solo la mueve el servidor** |
| `done` | bool | solo con `once`: ya hecha (deja de estar activa). **Solo lo mueve el servidor** (marcar / deshacer) |
| `assign_mode` | `fixed` / `rotation` / `anyone` | obligatorio; `fixed` = «personas concretas» (una o varias) |
| `assignees` | relación múltiple a `users`, ordenada | personas concretas, 1–20, sin repetir (solo con `fixed`) |
| `assignee` | relación a `users` | **compatibilidad**: la primera de `assignees` (la pone el servidor). Si un cliente antiguo manda solo `assignee`, se toma como `assignees = [assignee]` |
| `rotation` | relación múltiple a `users`, ordenada | personas de los turnos, máx. 20 (solo con `rotation`) |
| `turn` | relación a `users` | a quién le toca ahora (solo con `rotation`). **Solo lo mueve el servidor** |
| `paused` | bool | pausada: no sale en la agenda ni se puede marcar |
| `created_by` / `updated_by` | relación a `users` | las pone el servidor; `created_by` es inmutable |
| `created` / `updated` | fecha | automáticas |

Como máximo **200 tareas por casa** (incluidas las pausadas; sin contar las de una vez ya hechas, con o sin fecha): crear la 201 responde 400 «Esta casa ya tiene el máximo de 200 tareas.». Deshacer una de una vez hecha siempre se permite, aunque deje la casa por encima del máximo. Las de una vez hechas (con o sin fecha) se guardan hasta **1000 por casa**: al marcar una más se borran las hechas más antiguas (por cuándo se marcaron), con su historial; así su número no crece sin tope sin bloquear a la casa (la web no las lista para borrarlas a mano).

Los parámetros que no corresponden al tipo de repetición o al modo de asignación se vacían al guardar.

**`chores_completions`** — historial (solo lectura por la API).

| Campo | Tipo | Notas |
|---|---|---|
| `task` | relación a `chores_tasks` | obligatoria; al borrar la tarea se borra su historial (D12) |
| `task_title` | texto | copia del título al marcarla |
| `kind` | `done` / `skipped` | hecha o saltada |
| `done_by` | relación a `users` | quién la marcó |
| `due_to_people` | relación múltiple a `users` | a quiénes les tocaba (vacío = cualquiera); las marcas anteriores a #151 se migraron desde `due_to` |
| `due_to` | relación a `users` | **compatibilidad**: la primera de `due_to_people` |
| `due_on` | fecha | qué vez era; vacía en la marca de una tarea sin fecha |
| `done_at` | fecha | cuándo se marcó (UTC) |
| `prev_due_on` / `prev_turn` | fecha / relación | estado de la tarea antes de marcar, para deshacer |
| `created` | fecha | automática |

Si se borra una cuenta, las referencias a ella se vacían (PocketBase); una tarea de personas concretas o por turnos que se queda sin personas se trata como «Cualquiera».

**Migración** `1796947200_chores_people_undated` (#151): añade `once`, `done`, `assignees` y `due_to_people` (y `due_on` del historial pasa a opcional); las tareas `fixed` existentes pasan a `assignees = [assignee]` sin tocar su próxima vez, y el historial a `due_to_people = [due_to]`. El `down` borra las tareas sin fecha (con su historial) y las marcas sin vez de tareas que pasaron a repetitivas, y quita los campos nuevos.

## Permisos

Todas las reglas parten de `rules.ModuleMember("household", "chores")`: miembro de la casa **y** módulo activo. Con el módulo desactivado nadie lee ni cambia nada (ni por `/api/collections` ni por `/api/m`), pero los datos se conservan y vuelven al reactivarlo.

| Colección | Leer (API y realtime) | Escribir por la API de registros |
|---|---|---|
| `chores_tasks` | miembros | **cualquier miembro** crea, edita y borra (D4); `household` no cambia (tampoco a otra casa del mismo usuario); `created_by`, `updated_by`, `turn` y `done` del cuerpo se ignoran al editar (`turn` y `done` también al crear); `due_on` también, salvo en las `once` (#173) |
| `chores_completions` | miembros | nadie (create/update/delete `null`); solo las rutas del módulo |

Hooks del modelo (en cualquier escritura): título, icono, repetición coherente con su tipo, personas **añadidas** a `assignees` o a `rotation` miembros de la casa (máx. 20; las repetidas se quedan una vez), `household` y `created_by` inmutables, `due_on` normalizado a las 12:00 locales (opcional con `once`), `once` nunca por turnos (#150 D1).

Al **crear** por la API: `created_by`/`updated_by` = quien crea; `turn` = la primera persona de `rotation`; `done` = falso; con `once`, `due_on` opcional = el día de la tarea (mismo formato y rango que la primera vez: «La fecha no puede ser anterior a hoy.», «La fecha no puede ser dentro de más de un año.»; sin ella, sin fecha, #173); si no, `due_on` opcional = primera vez (hoy por defecto). Se acepta `"YYYY-MM-DD"` (ese día de la casa) o un instante (su día en la zona de la casa, p. ej. las 12:00 locales en UTC como en `expenses`). No puede ser anterior a hoy ni de más de un año vista; con días de la semana o mensual se mueve al primer día que toque.

Al **editar**: `updated_by` = quien edita. Si cambia la repetición, el servidor recalcula la vez pendiente **desde hoy**: días de la semana y mensual, el primer día que toque desde hoy; cada N días, la vez actual acotada entre hoy y hoy + N. Con `once` (#173), `due_on` del cuerpo pone, cambia (mismo rango que al crear; el día que ya tenía se acepta aunque esté atrasado) o quita (`""`) el día; si no se manda, se conserva. De repetitiva a `once` se quita la fecha salvo que se mande `due_on`; de `once` a repetitiva empieza el primer día que toque desde hoy y vuelve a estar pendiente aunque estuviera hecha (#150 D7). Si cambia `rotation` y la persona del turno ya no está en ella, el turno pasa a la primera.

Errores (400, en español), p. ej.: «El título es obligatorio.» · «El título no puede superar 60 caracteres.» · «El icono no es válido.» · «Elige cómo se repite la tarea.» · «La repetición debe ser entre 1 y 365 días.» · «Elige al menos un día de la semana.» · «Elige el día del mes (del 1 al 31).» · «Elige a quién le toca la tarea.» · «Elige a la persona o personas a las que les toca.» · «Elige como mucho 20 personas.» · «Elige al menos una persona para los turnos.» · «Cada persona elegida debe ser miembro de la casa.» · «Cada persona de los turnos debe ser miembro de la casa.» · «Las tareas de una vez no pueden ir por turnos.» · «La primera vez no puede ser anterior a hoy.» · «La primera vez no puede ser dentro de más de un año.» · «La fecha no puede ser anterior a hoy.» · «La fecha no puede ser dentro de más de un año.»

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
- Al **salir** alguien de la casa (o ser quitado), en la misma transacción: sale de todas las rotaciones de esa casa (si le tocaba, pasa al siguiente) y de todas las tareas de personas concretas; una tarea de personas concretas o una rotación que se queda vacía pasa a «Cualquiera». Si vuelve a entrar no se reincorpora solo. (Hook del módulo sobre el borrado de `memberships`; el núcleo no cambia.)

## API

Rutas propias bajo `/api/m/chores/households/{householdId}` (`modules.Routes`): sin sesión → 401; sin membership o módulo desactivado → 403; límite de peticiones del núcleo. Una tarea de otra casa → 404 «La tarea no existe.». Solo devuelven datos de la casa de la ruta.

| Método y ruta | Cuerpo | Respuesta |
|---|---|---|
| `POST /tasks/{taskId}/done` | `{ "due_on": "YYYY-MM-DD" }` (la vez que se marca; también vale el `due_on` guardado). Tarea sin fecha: `{}` (sin `due_on`) | `{ "task": <registro>, "completion": <registro> }`. De una vez: la tarea queda `done: true` (conserva su `due_on`); la marca de una sin fecha, con `due_on` vacía |
| `POST /tasks/{taskId}/skip` | igual (no vale para tareas de una vez, con fecha o sin ella) | igual, con `kind: "skipped"`; el turno no cambia |
| `POST /tasks/{taskId}/postpone` | `{ "due_on": "YYYY-MM-DD", "to": "YYYY-MM-DD" }` (`to` opcional: por defecto el día siguiente a la vez o a hoy, el que sea posterior). Vale para las de una vez con fecha (#173), no para las sin fecha | `{ "task": <registro> }`. Sin entrada en el historial |
| `POST /tasks/{taskId}/undo` | `{ "completion": "<id>" }` | `{ "task": <registro> }`. Borra la entrada y devuelve `due_on` y `turn` a como estaban; en una de una vez, `done: false` (vuelve a pendientes, con el día que tenía) |
| `GET /agenda` | `from`, `to` (`YYYY-MM-DD`, ambos incluidos; por defecto hoy y hoy + 6; máx. 31 días; `from` entre hoy − 366 y hoy + 366 días) | `Agenda` (abajo) |

Las acciones son **transaccionales**: se relee la tarea dentro de la transacción y, si `due_on` ya no es la vez pendiente (doble toque, otra persona se adelantó; en una de una vez: ya hecha; en una sin fecha se mandó un `due_on`; en una con fecha no se mandó), **409** «Esta tarea ya estaba hecha o ha cambiado. Actualiza la lista.» sin escribir nada. Otros errores: 400 «Indica qué vez estás marcando.», «La tarea está en pausa.», «Elige un día válido.», «Elige un día entre hoy y la siguiente vez, después de la fecha prevista.» (posponer: `to` posterior a la vez, no anterior a hoy y como mucho la vez que vendría después), «Elige un día a partir de hoy, después de la fecha prevista y como mucho dentro de un año.» (posponer una de una vez con fecha, #173), «Indica qué marca quieres deshacer.», «Las tareas sin fecha no se pueden saltar ni posponer.» (#150 D4), «Las tareas de una vez no se pueden saltar.» (con fecha, #173); 404 «Esa marca ya no existe.»; 409 «La tarea ha cambiado desde que se marcó; ya no se puede deshacer.» (deshacer una marca sin fecha de una tarea que ahora es repetitiva, o la de una repetitiva que ahora es de una vez); 409 «Solo se puede deshacer la última marca de cada tarea.».

`Agenda`:

```json
{
  "from": "2026-11-30", "to": "2026-12-06", "today": "2026-11-30", "timezone": "Europe/Madrid",
  "items": [{
    "task": "<id>", "title": "Sacar la basura", "icon": "🗑️",
    "day": "2026-11-30", "due_on": "2026-11-30 11:00:00.000Z",
    "assign_mode": "rotation", "assignee": "<userId o vacío = cualquiera>",
    "assignees": ["<userId>", "…"],
    "pending": true, "overdue": false
  }],
  "undated": [{
    "task": "<id>", "title": "Pintar los radiadores", "icon": "🖌️",
    "assign_mode": "fixed", "assignee": "<la primera>", "assignees": ["<userId>", "…"]
  }]
}
```

- `assignees`: a quiénes les toca (las personas concretas que siguen en la casa, o la persona del turno); vacío = cualquiera. `assignee` es la primera (compatibilidad).
- `undated`: las tareas sin fecha pendientes (ni hechas ni pausadas), por título, sea cual sea el periodo. Nunca salen en `items` (#150 D6).
- Una tarea de una vez **con fecha** (#173) pendiente sale en `items` una sola vez, en su día (`pending: true`; si ya pasó, `overdue: true` como una vez atrasada), y nunca en `undated`; hecha, no sale.

- Una entrada por vez: la pendiente (`pending: true`; `overdue: true` si su día es anterior a hoy) y las proyectadas suponiendo que cada una se hace en su día, con a quién le tocaría por turnos.
- Una atrasada sale **una sola vez**, con su día original, si hoy está en el rango.
- Tareas pausadas excluidas. Orden por día, título e id. 400 «El periodo no es válido.» (formato, o `from` a más de 366 días de hoy) o «El periodo debe ser de 1 a 31 días.».

Lectura de tareas e historial con la API de registros (`/api/collections/chores_tasks/records`, `/api/collections/chores_completions/records`, filtrando por `household`; el historial por `done_at` del mes en la zona de la casa). La última marca de una tarea es la de `done_at` más reciente.

**Para E8 (recordatorios):** `chores.DueToday(app, householdID, now)` devuelve las veces pendientes de hoy o atrasadas de las tareas activas con día (repetitivas y de una vez con fecha, #173), con a quiénes les tocan; `chores.PendingUndated(app, householdID)` devuelve las sin fecha pendientes.

### `chores.Service` (para otros módulos, #159)

Lo pueden usar los módulos que declaren `chores` como dependencia (obligatoria u opcional). Crear desde la web y desde el servicio comparten el mismo camino (`prepareNewTask` e `insertTask` en `hooks.go`; la validación es el hook `validateTask`).

```go
svc := chores.NewService()
ids, err := svc.CreateTasks(app, chores.CreateTasksInput{
    HouseholdID: h, ActorID: userID,
    Tasks: []chores.NewTask{{
        Title: "Sacar la basura", Repeat: chores.RepeatWeekdays, Weekdays: []string{"thu"},
        AssignMode: chores.AssignFixed, People: []string{luisID},
    }, {
        Title: "Limpiar el horno", Repeat: chores.RepeatOnce, AssignMode: chores.AssignAnyone,
    }},
}) // → ids en orden, error
err = svc.ValidateTasks(app, in) // mismas comprobaciones, no guarda nada
```

- `NewTask`: `Title`, `Icon`; `Repeat` (`every_days` con `IntervalDays`, `weekdays` con `Weekdays` `mon`…`sun`, `monthly` con `MonthDay`, `once` = una vez); `AssignMode` (`fixed` con una o varias `People`, `rotation` con `People` en orden de turno —no en tareas sin fecha—, `anyone` sin `People`); `FirstDay` (`YYYY-MM-DD` local, de hoy a un año vista; `""` = hoy; con `once`, el día de la tarea y `""` = sin fecha, #173).
- La tarea es **idéntica a una creada a mano**: mismas validaciones y normalización, primera vez (nunca antes de hoy ni a más de un año; se mueve al primer día que encaje), turno (el primero de la lista), `created_by`/`updated_by` = actor, tope de 200 tareas (las sin fecha hechas no cuentan) y actividad `task_created`. Crear una tarea no manda push (igual que a mano).
- Todo o nada, en una transacción; se le puede pasar la app de una transacción del llamante. Como mucho `chores.MaxCreateTasks` (50) por llamada.
- Errores `*router.ApiError` en español: 403 si el actor no existe, no es miembro (también admin de plataforma sin membership o casa inexistente) o el módulo está desactivado; 400 con «Tarea N: …» si una tarea no es válida (personas que no son miembros de la casa, días de la semana desconocidos, fecha con formato incorrecto, etc.), «No hay tareas que crear.», tope de la casa o de la llamada.
- Sin campo de nota: las tareas no tienen notas (la issue lo pedía como opcional; añadirlo requeriría una migración y otra issue).

Pruebas en `server/internal/modules/chores/create_service_test.go` (igual que a mano, validación, aislamiento entre casas, todo o nada y tope).

## Actividad (D10)

En la misma transacción que la tarea, `module_id = "chores"`:

| Acción | Cuándo | Resumen |
|---|---|---|
| `task_created` | crear una tarea | «Ha añadido una tarea» |

Sin título. Editar, borrar, marcar, saltar, posponer y deshacer no dejan evento (quedan en el historial del módulo).

## Web

Módulo `web/src/modules/chores/` (manifiesto en `module.ts`, registrado en `web/src/modules/index.ts`): nombre «Tareas», icono 🧹, ruta `/h/{casa}/chores`, widget del panel y lugar 30 en la navegación. Sin modo sin conexión (D11): con la red caída se ve el aviso «Sin conexión» con «Reintentar». La web **nunca calcula repeticiones ni turnos**: todo sale de la agenda del servidor; solo calcula «hoy» y los meses del historial en la zona de la casa (`days.ts`), el resumen de la repetición en lenguaje natural del formulario (`repeat.ts`) y la frase de a quién le toca con varias personas (`people.ts`).

Pantalla **Tareas**, con «Nueva tarea» siempre arriba y dos grupos de botones:

- **Hoy** (D8): atrasadas arriba («Atrasada · desde el jueves»), luego las de hoy. Cada vez pendiente tiene «Hecho» y «⋯» (posponer o saltar). Una de una vez con fecha (#173) sale como cualquier vez en su día (y atrasada si pasó), nunca en «Sin fecha». Debajo, el bloque **«Sin fecha»** (#150 D6) con las tareas sin fecha pendientes (`undated` de la agenda), solo con «Hecho» (#150 D4: sin saltar ni posponer; editar, pausar y borrar desde «Todas las tareas»). Si no hay nada para hoy se dice («No hay tareas para hoy») y el bloque sigue debajo.
- **Semana**: los 7 días de la agenda con las veces previstas y a quién le tocarían por turnos; solo la pendiente se puede marcar. Días sin nada: «Nada previsto». Las de una vez con fecha salen en su día (#173); las sin fecha no salen (no tienen día).
- **Por persona**: cada miembro con su avatar (color) **y su nombre**, cuántas le tocan esta semana y, aparte, cuántas sin fecha («· 2 sin fecha»); una vez de varias personas sale con cada una; antiguos miembros aparte y «Para cualquiera» al final.
- **Todas las tareas**: incluidas las pausadas («En pausa»), con su repetición («Una vez, sin fecha» en las sin fecha; en las de una vez con fecha, su día: «Una vez, mañana», «Una vez, el miércoles, 2 de diciembre» o «Una vez · Atrasada · desde el viernes», #173) y a quién le toca («Ana y Luis»); las sin fecha ya hechas no salen (`done = false`, #150 D5); tocar una la abre para editarla o borrarla; «Pausar» / «Reanudar» (D12).
- **Historial**: por mes en la zona de la casa (‹ ›), filtros por persona y por tarea (también las sin fecha ya hechas con marcas en el mes); «Hecha/Saltada por X · le tocaba a Y» o «les tocaba a Y y Z» (`due_to_people`), cuándo se marcó y qué vez era (nada en una sin fecha). «Deshacer» solo en la última marca de cada tarea (D13); en una sin fecha la devuelve a pendientes; en un mes pasado no sale si la tarea tiene marcas posteriores.

A quién le toca: **«Te toca a ti»** si es la persona que mira, **«Le toca a {nombre}»** para los demás, y con varias personas **«Te toca a ti y a Ana»** (tú primero) o **«Les toca a Ana y Luis»**, con el avatar de cada una; «Cualquiera» o «Antiguo miembro». Con muchas personas la línea se parte sin desbordar. Igual en la página y en el widget.

Tras «Hecho» o «Saltar», un aviso (`aria-live`) dice qué ha pasado con «Deshacer». Un 409 (doble toque, otra persona se adelantó) o un 404 se explican en línea y refrescan la lista. Marcar una sin fecha envía `{}` (sin `due_on`); una de una vez con fecha envía su día, como una repetitiva (#173); el 409 de deshacer la marca de una tarea que cambió de tipo se muestra en línea con el mensaje del servidor.

Menú de una vez (hoja inferior, D6): «Posponer a mañana» (el día siguiente a la vez o a hoy, el posterior), «Otro día» con fecha (el servidor comprueba el máximo y su error se ve en la hoja) y «Saltar esta vez», con la explicación de que la próxima le sigue tocando a la misma persona. En una de una vez con fecha (#173) solo se puede posponer (hasta un año vista; el error del servidor se ve en la hoja): ni «Saltar esta vez» ni su explicación. Se sabe que es de una vez por la tarea de «Todas las tareas» (la agenda no trae el tipo).

Formulario de tarea (hoja inferior): título, icono opcional, «Se repite» (cada cuántos días / días de la semana / día del mes, con el resumen en lenguaje natural y aviso de «el último día» para 29–31, o **«Una vez»**, resumida como «Una vez, sin fecha» o «Una vez, el jueves, 3 de diciembre»), con «Una vez» el campo **«¿Para cuándo? (opcional)»** (#173: fecha vacía por defecto; «Quitar fecha» de 44 px la vacía y devuelve el foco al campo; «La fecha no puede ser anterior a hoy.» / «La fecha no puede ser dentro de más de un año.» en línea si se pone o cambia; el día que ya tenía se conserva aunque esté atrasado; al crear se manda `due_on` solo si hay día y al editar solo si cambia, `""` para quitarlo; si el servidor rechaza el campo, «La fecha no es válida.»), «Primera vez» (hoy en la zona de la casa; solo al crear y no en las de una vez; al editar se ve la próxima vez y que se recalcula si cambia la repetición), «¿A quién le toca?» (**personas concretas** / por turnos / cualquiera). Personas concretas: casillas con avatar y nombre, una o varias (por defecto, quien crea), también en las repetitivas; «Elige a la persona o personas a las que les toca.» si no hay ninguna. Por turnos: quién participa (casillas) y el orden con subir/bajar accesibles; no se ofrece con «Una vez» (#150 D1: si estaba elegido, pasa a personas concretas). Al editar se puede cambiar el tipo (#150 D7): de repetitiva a una vez avisa de que se quitará la fecha si no se elige día; de sin fecha a repetitiva, de que empieza hoy. Avisa si alguien de la tarea ya no está en la casa. Borrar pide confirmación y dice cuántas veces anotadas se borran con ella; sugiere pausarla.

Widget (D9): «Quedan N para hoy (M atrasadas).» (las de una vez con fecha de hoy o atrasadas cuentan, #173), hasta 3 veces pendientes (primero las tuyas) con «Hecho» directo y «Deshacer»; después, si hay sin fecha pendientes, «Y N sin fecha: A, B y C.» (hasta 3 títulos, primero las tuyas, y «y N más»; no cuentan como de hoy, #150 D6), y «Ver tareas».

| Estado | Hoy / Semana / Por persona | Todas las tareas | Historial | Widget |
|---|---|---|---|---|
| Carga | esqueleto «Cargando tareas…» | «Cargando tareas…» | «Cargando historial…» | esqueleto |
| Vacío | sin tareas: «Aún no hay tareas» con «Crear la primera»; con tareas: «No hay tareas para hoy» (y el bloque «Sin fecha» si las hay) | «Aún no hay tareas» con «Crear la primera» | «Nada anotado en {mes}»; con filtros, «Nada con estos filtros» con «Quitar filtros» | «Nada pendiente hoy.» (y la línea de las sin fecha si las hay) |
| Error esperado (sin conexión, 403) | aviso con «Reintentar» | aviso con «Reintentar» | aviso con «Reintentar» | aviso con «Reintentar» |
| Error inesperado | `ErrorBoundary` | `ErrorBoundary` | `ErrorBoundary` | `ErrorBoundary` del widget |

Todo lo del módulo vive en la caché bajo su casa y la página se reinicia al cambiar de casa (vista, aviso y hojas no pasan de una a otra). Crear una tarea refresca la actividad. Diseño a 375 px con objetivos táctiles de 44 px o más; los títulos largos y los nombres largos se parten en varias líneas.

## Push

Aviso «Tareas de hoy» (E8, #141), tipo `chores.today`, activado por defecto (cada persona lo apaga en «Avisos»). Solo a través del núcleo `notify` (`server/internal/modules/chores/push.go`).

- **Cuándo:** tarea `choresToday` del cron cada minuto. Para cada casa con el módulo activo cuya hora local esté **entre las 09:00 y las 12:00** se llama a `DueToday`; lo que no salga a las 09:00 (servidor caído) se recupera hasta las 12:00 (D6). La hora local sale de la zona de la casa y cubre los cambios de hora.
- **Para quién y qué (D8):** un resumen por miembro con lo suyo (tareas en las que está entre las personas concretas o su turno), lo de «cualquiera» y lo atrasado de ambos. Las sin fecha nunca (#150 D3). Quien no tiene nada no recibe aviso.
- **Idempotencia:** clave `today:<casa>:<fecha local>`: uno por persona, casa y día.
- **Texto** (análisis §6, D10): título «Casa Pérez · Tareas de hoy»; cuerpo «Hoy te tocan 3 tareas: Fregar, Basura y 1 más (1 atrasada)» o «Hoy te toca 1 tarea: Barrer». Abre `/h/<casa>/chores`. Caduca a las 23:59 locales; `Topic` y `Tag` `chores-<casa>`.

Aviso «Tareas sin fecha» (#151), tipo `chores.undated`, activado por defecto y desactivable en «Avisos».

- **Cuándo (#150 D2):** tarea `choresUndated` del cron cada minuto; los **lunes entre las 10:00 y las 13:00** hora de la casa (lo que no salga a las 10:00 se recupera hasta las 13:00; cubre los cambios de hora).
- **Para quién y qué:** por miembro, las sin fecha pendientes (`PendingUndated`: ni hechas ni pausadas) en las que está entre las personas concretas **más** todas las de «cualquiera». Quien no tiene ninguna no recibe aviso.
- **Idempotencia:** clave `undated:<casa>:<fecha local del lunes>`: uno por persona, casa y semana.
- **Texto:** título «Casa Pérez · Tareas sin fecha»; cuerpo «Tienes 1 tarea pendiente: Pintar los radiadores», «Tienes 2 tareas pendientes: A y B» o «Tienes 3 tareas pendientes: A, B y 1 más» (por título). Abre `/h/<casa>/chores`. Caduca el domingo a las 23:59 locales; `Topic` y `Tag` `chores-undated-<casa>`.

## Pruebas

**Servidor** (`server/internal/modules/chores/*_test.go`):

- **Aislamiento** (`coretest.AssertIsolation`) de `chores_tasks` y `chores_completions` (esta en modo solo lectura): listar, ver, crear, editar, borrar y mover entre casas, con el caso trampa de un usuario de dos casas.
- Módulo desactivado (API genérica y rutas) y datos intactos al reactivar; rutas con 401/403/404; agenda con tareas en dos casas.
- Personas que no son miembros en `assignee`/`rotation`; validaciones; autoría; `due_on`/`turn` no modificables por el cliente; actividad sin título; salida de un miembro.
- Repetición (tablas en Europe/Madrid y Australia/Sydney): cada N días tarde y por adelantado, días de la semana atrasada y adelantada, mensual 31 en febrero (bisiesto y no) y abril, cambios de hora de marzo y octubre, 23:59 y 00:01 locales.
- Turnos deterministas, saltar, posponer, deshacer (solo la última), atrasadas sin acumular y doble marca (secuencial y concurrente: una sola entrada y 409).
- #151: tareas sin fecha (alta, sin turnos, marcar/deshacer/doble marca concurrente, sin saltar ni posponer, pausadas, cambio de tipo al editar, fuera del máximo al estar hechas), varias personas (validaciones, repetitivas, agenda y `DueToday`, salida de un miembro), compatibilidad con `assignee`, migración sobre datos existentes con `down`, aislamiento (matriz con una sin fecha de personas concretas, asignar a alguien de otra casa, acciones y bloque `undated` de otra casa) y aviso semanal (Madrid y Sídney, ventana y recuperación, cambio de hora, idempotencia, preferencia apagada, módulo desactivado, pausadas y hechas fuera, sin fecha fuera del resumen diario).
- #173 (`dated_once_test.go`): de una vez con fecha al crear y editar (con y sin fecha, quitarla, atrasada conservada, fuera de rango, sin turnos, cambio de tipo), agenda (su día, una sola vez, atrasada, `DueToday`, fuera de `undated`, fuera al hacerla), hecho/deshacer/posponer y sin saltar, `Service` con `FirstDay` + `once` y matriz de aislamiento con una de una vez con fecha.

**Web** (`web/src/modules/chores/*.test.ts(x)`, Vitest): días y meses en la zona de la casa (distinta de la del navegador) y etiquetas; resumen y validación de la repetición; estados de carga, vacío, error (sin conexión, 403, inesperado al `ErrorBoundary`) y datos de cada vista y del widget; «Te toca a ti» / «Le toca a {nombre}»; hecho, deshacer, saltar, posponer y doble marca (409); Semana y Por persona; alta por turnos con orden, mensual 31, edición con antiguos miembros; pausar, borrar con recuento; historial con «Deshacer» solo en la última; cambio de casa. #152: frase de varias personas (`people.test.ts`), bloque «Sin fecha» en Hoy (solo «Hecho», marca sin `due_on`), fuera de Semana, cifra aparte en Por persona, línea del widget, alta sin fecha para dos personas (sin primera vez ni turnos, validación de personas), cambio de tipo al editar en los dos sentidos, «Todas las tareas» sin las hechas, historial con varias personas y 409 de deshacer en línea. #173: «Una vez» con «¿Para cuándo? (opcional)», alta con y sin fecha (payload con o sin `due_on`), fecha anterior a hoy o a más de un año en línea, errores del servidor en línea, editar poniendo, conservando (atrasada, sin `due_on`) y quitando la fecha (`""`), de repetitiva a una vez con fecha, resumen en «Todas las tareas» (`onceSummary`), agenda con una de una vez con fecha atrasada (su día al marcar y al posponer, menú sin «Saltar») y widget.

**De punta a punta** (`web/e2e/chores.spec.ts`, Playwright a 375 px con dos miembros de una casa y una persona de otra): A crea una tarea diaria por turnos entre B y A; B la ve en «Hoy», la marca y el turno pasa a A (agenda: A, B, A… los días siguientes); aparece en el historial; deshacer la devuelve a hoy y a B; saltar mantiene a B; posponer la mueve a mañana sin anotarla; el widget del panel muestra las de hoy y permite «Hecho»; quien es de otra casa no ve ni abre nada (pantalla y API: listar, ver, crear, editar, borrar, agenda y acciones) y con el módulo desactivado no hay pantalla, widget ni API, y las tareas y el historial vuelven al reactivarlo. #152: A crea «Pintar los radiadores» sin fecha para A y B; B la ve en «Sin fecha» como suya («Te toca a ti y a Ana», sin «⋯»), no sale en «Semana», la marca (hecha para las dos, fuera de «Todas las tareas»), sale en el historial «Hecha por Beto · les tocaba a Ana y Beto», deshacer la devuelve a pendientes y el widget la muestra aparte; quien es de otra casa no la ve ni puede marcarla (API).

## Fuera de alcance

Puntos y marcador, que cada persona marque su parte, turnos «por parejas», avisos push distintos del resumen de la mañana y del semanal de las sin fecha, modo sin conexión, subtareas, fotos de «hecho», estadísticas de reparto, «cada N semanas» y «último viernes del mes».
