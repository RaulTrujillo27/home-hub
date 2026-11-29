# Lista de la compra (`shopping`)

> Borrador de la fase 1 (backend, #76). Se completa en la fase 3 (#78) con la web, el offline y las pruebas e2e.

Listas comunes de la casa que se pueden usar sin conexión: cada miembro ve en segundos lo que otro añade o marca, y al volver la red los cambios hechos sin cobertura se envían sin perderse ni duplicarse. Sin dependencias. Código en `server/internal/modules/shopping/` (y `web/src/modules/shopping/` en la fase 2). Decisiones D1–D10 aprobadas en #6.

## Datos

Todas las colecciones llevan `household` (relación obligatoria, `cascadeDelete`) e índice que empieza por `household`. Fechas en UTC.

**`shopping_lists`** — listas de la casa.

| Campo | Tipo | Notas |
|---|---|---|
| `name` | texto | 1–60, no solo espacios, sin caracteres de control |
| `is_default` | bool | solo la pone el backend; una por casa (índice único parcial) |
| `position` | entero | 0–10000, orden de las listas |
| `created` / `updated` | fecha | automáticas |

Cada casa tiene siempre la lista por defecto **"Súper"** (D3): se crea en la misma transacción al activar el módulo y, si faltara, en el primer uso (`sync` o `shopping.Service`). Es idempotente: activar varias veces o desactivar y reactivar no crea otra.

**`shopping_items`** — productos. El id lo genera el cliente (15 caracteres `[a-z0-9]`).

| Campo | Tipo | Notas |
|---|---|---|
| `list` | relación a `shopping_lists` | obligatoria, de la **misma casa**; `cascadeDelete` |
| `name` | texto | 1–100, sin caracteres de control |
| `quantity` | número | opcional (0 = sin cantidad), decimales, 0–99999 (D9) |
| `unit` | texto | opcional, máx. 20 (D9; las sugerencias de unidad son de la web) |
| `category` | select | opcional: `fruit_veg`, `meat_fish`, `dairy_eggs`, `bakery`, `pantry`, `frozen`, `drinks`, `cleaning`, `hygiene`, `other` (D2) |
| `note` | texto | máx. 300 |
| `added_by` | relación a `users` | quien lo añadió; inmutable |
| `checked`, `checked_by`, `checked_at` | bool, usuario, fecha UTC | los pone el servidor al marcar; se vacían al desmarcar |
| `source`, `source_ref` | `manual` \| `recipe`, texto | inmutables; `recipe` solo por `shopping.Service` |
| `rev` | entero | revisión del producto (+1 por cada cambio aplicado) |
| `versions` | json | revisión en la que cambió por última vez cada campo |

**`shopping_category_order`** — orden de las categorías fijas en la casa (D2): una fila por casa (único), `order` = las 10 categorías, cada una una vez. Sin fila, la web usa el orden por defecto (el de la tabla anterior).

**`shopping_suggestions`** — histórico para autocompletar (D8): `name` (última forma escrita), `name_key` (minúsculas y espacios simples, único por casa), `category` y `unit` usadas por última vez, `uses`, `last_used`. Sobrevive a "vaciar marcados". También sirve para **recordar la categoría por producto** (D2): un producto nuevo sin categoría recibe la última usada con ese nombre en la casa.

**`shopping_sync_ops`** — registro de operaciones de sincronización aplicadas (`user`, `op_id`, `item`, `kind`): da la idempotencia y recuerda quién borró cada producto (D1). Único por casa + usuario + `op_id`.

## Permisos

Todas las reglas parten de `rules.ModuleMember("household", "shopping")`: miembro de la casa **y** módulo activo. Con el módulo desactivado nadie lee ni cambia nada (ni por `/api/collections` ni por `/api/m`), pero los datos se conservan y vuelven al reactivarlo. Cualquier miembro puede hacerlo todo (D4).

| Colección | Leer (API y realtime) | Escribir |
|---|---|---|
| `shopping_lists` | miembros | crear, renombrar, ordenar y borrar por la API de registros; `is_default` no se puede poner, quitar ni borrar ("Súper" no se borra); `household` inmutable |
| `shopping_items` | miembros | **solo backend**: `POST …/sync`, vaciar marcados y `shopping.Service` |
| `shopping_category_order` | miembros | solo backend: `PUT …/category-order` |
| `shopping_suggestions` | miembros | solo backend; borrar una con `DELETE …/suggestions/{id}` |
| `shopping_sync_ops` | miembros | solo backend |

Los productos no se escriben por la API genérica para que nadie se salte las versiones por campo que resuelven los conflictos. Además, un hook del modelo impide, venga de donde venga el cambio, que un producto apunte a una lista de otra casa o cambie `household`, `added_by` o `source`.

Las suscripciones realtime de PocketBase aplican la regla de lista a cada evento: un usuario de otra casa no los recibe (test `TestShoppingRealtimeIsolation`).

## API

Lectura con la API de registros (`/api/collections/<colección>/records?filter=household="<id>"`) y realtime (`shopping_items/*`, `shopping_lists/*`). Rutas propias bajo `/api/m/shopping/households/{householdId}` (`modules.Routes`): sin sesión → 401; sin membership o módulo desactivado → 403; límite de 120 peticiones/minuto por persona.

| Método y ruta | Cuerpo | Respuesta |
|---|---|---|
| `POST /sync` | `{ "ops": [SyncOp] }` (máx. 100) | `{ "results": [SyncResult] }` en el mismo orden (ver [ARCHITECTURE §7](../ARCHITECTURE.md#7-offline-lista-de-la-compra-y-realtime)) |
| `POST /lists/{listId}/clear-checked` | — | `{ "deleted": n }`; 404 "Esa lista no existe en esta casa." |
| `GET /suggestions?q=texto` | — | `{ "items": [suggestion] }`: hasta 10 de la casa cuyo nombre contiene `q` (sin `q`, las más usadas), por usos y uso reciente; 400 si `q` > 100 |
| `DELETE /suggestions/{id}` | — | 204; 404 "Esa sugerencia no existe en esta casa." |
| `PUT /category-order` | `{ "order": [10 categorías] }` | `{ "order": [...] }`; 400 "El orden debe incluir cada categoría una sola vez." |

Listas: `POST/PATCH/DELETE /api/collections/shopping_lists/records[/<id>]` con `{ household, name, position }`. Una petición no permitida responde 400 al crear y 404 al editar o borrar.

### `shopping.Service` (para otros módulos)

```go
shopping.NewService().AddItems(app, shopping.AddItemsInput{
    HouseholdID: h, ListID: "" /* "" = Súper */, ActorID: userID, SourceRef: recipeID,
    Items: []shopping.NewItem{{Name: "Tomate", Quantity: 4, Unit: "ud"}},
}) // → ids, error
```

Crea los productos con `source = "recipe"` en una transacción, valida que el actor sea miembro con el módulo activo (403) y que la lista sea de la casa (400), y registra `items_added`. Es lo único que `meals` (E7) puede usar, declarando `shopping` como dependencia.

## Actividad (D5: solo resúmenes)

En la misma transacción que el cambio, `module_id = "shopping"`:

| Acción | Cuándo | Resumen |
|---|---|---|
| `list_created` | crear una lista | "Ha creado la lista «Farmacia»" |
| `list_deleted` | borrar una lista (y sus productos) | "Ha borrado la lista «Farmacia»" |
| `checked_cleared` | vaciar marcados (si había alguno) | "Ha vaciado los marcados de «Súper» (12 productos)" |
| `items_added` | `shopping.Service.AddItems` | "Ha añadido 8 productos a «Súper» desde una receta" |

Añadir, editar, marcar o borrar productos sueltos no deja evento. Los resúmenes solo llevan el nombre de la lista y números.

## Web y sin conexión (fase 2, #77)

Código en `web/src/modules/shopping/`. Resumen; la versión final llega con la fase 3 (#78).

- **Datos locales:** una base IndexedDB (Dexie) por usuario y casa (`hub-shopping-<usuario>-<casa>`) con listas, productos (copia del servidor y lo que se ve), cola de cambios (outbox), sugerencias, orden de categorías y avisos. TanStack Query lee de ahí (`moduleKey(casa, "shopping", "local")`). Si el navegador no deja guardar (modo privado o sin espacio), se avisa y funciona en memoria, solo con conexión.
- **Outbox:** cada cambio de un producto (añadir, editar, marcar, borrar) se guarda en la base y en la cola en la misma transacción, con id de producto e id de operación generados en el cliente, y se ve al instante con "Sin enviar". La cola se envía en orden y en lotes de 100 a `POST …/sync` al abrir, al volver la red y al reconectar el tiempo real; los fallos de red, 429 y 5xx se reintentan con espera creciente (2 s, 4 s… hasta 60 s); un rechazo sale de la cola con un aviso visible ("Ana borró «leche»" si ganó un borrado, D1). Al vaciarse la cola se recarga todo.
- **Vaciar marcados:** con conexión y sin cambios en cola usa la ruta del servidor (deja la actividad); si no, encola el borrado de los marcados de esa lista.
- **Listas y orden de categorías:** solo con conexión (API de registros y `PUT …/category-order`).
- **Tiempo real:** suscripción a `shopping_items` y `shopping_lists` de la casa; un evento antiguo no pisa uno más nuevo (`rev`); al reconectar se envía la cola y se recarga todo. Se cancela al salir de la casa o cerrar sesión.
- **Higiene:** cerrar sesión con cambios sin enviar pide confirmación (D10) y borra las bases del usuario; un 403 de `/api/m` borra la base de esa casa; otra casa usa otra base y otras claves de caché.

## Fuera de alcance

Push (E8), precios o presupuesto, fotos, compartir listas entre casas, catálogos o scraping de supermercados, fusión automática de duplicados (D7: el aviso "Ya está en la lista" es de la web), generación desde recetas (E7, que usará `shopping.Service`). Web, offline con Dexie, widget (D6) y aviso al cerrar sesión (D10): fase 2 (#77).
