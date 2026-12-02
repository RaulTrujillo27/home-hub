# Lista de la compra (`shopping`)

Listas comunes de la casa que se pueden usar sin conexión: cada miembro ve en segundos lo que otro añade o marca, y al volver la red los cambios hechos sin cobertura se envían sin perderse ni duplicarse. Sin dependencias. Código en `server/internal/modules/shopping/` y `web/src/modules/shopping/`; pruebas de punta a punta en `web/e2e/shopping.spec.ts`. Construido en las fases #76 (servidor), #77 (web) y #78 (e2e y documentación) de la épica #6, con las decisiones D1–D10 aprobadas en ella (todas según la recomendación):

| | Decisión |
|---|---|
| D1 | Borrado gana sobre edición: quien editaba ve «Ana borró «leche»». |
| D2 | Categorías fijas (10); cada casa las ordena; se recuerda la categoría de cada producto. |
| D3 | «Súper» siempre existe (se renombra, no se borra); más listas a voluntad; borrar una lista borra sus productos tras confirmar. |
| D4 | Cualquier miembro puede hacerlo todo. |
| D5 | Actividad solo con resúmenes, nunca por producto. |
| D6 | El panel muestra «Súper»: pendientes y añadir rápido. |
| D7 | Un producto ya pendiente avisa «Ya está en la lista»; nunca se fusiona. |
| D8 | Sugerencias del histórico de la casa (sobreviven a vaciar marcados) y se pueden olvidar. |
| D9 | Cantidad (con decimales) y unidad opcionales; unidad con sugerencias y texto libre. |
| D10 | Cerrar sesión con cambios sin enviar pide confirmación; al cerrar se borran las listas del dispositivo. |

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
    HouseholdID: h, ListID: "" /* "" = Súper */, ActorID: userID,
    Source: shopping.SourceRecipe /* o "" (por defecto) o shopping.SourceManual */, SourceRef: recipeID,
    Items: []shopping.NewItem{{Name: "Tomate", Quantity: 4, Unit: "ud"}},
}) // → ids, error
```

Crea los productos en una transacción, valida que el actor sea miembro con el módulo activo (403) y que la lista sea de la casa (400). El **origen** lo indica quien llama (#160):

- `Source: ""` o `shopping.SourceRecipe` → `source = "recipe"` con `SourceRef` y evento `items_added` («… desde una receta»). Es lo que usa `meals` (E7), sin cambios.
- `shopping.SourceManual` → el producto queda **igual que añadido a mano** por el actor (`source = "manual"`, `source_ref` vacío, `added_by` = actor) y, como un alta a mano, **sin evento de actividad**. Lo usa el asistente (D7 de #157). Con `SourceRef` → 400.
- Cualquier otro origen → 400 «El origen de los productos no es válido.».

El aviso push de productos añadidos sale en los dos casos (hook de creación). Lo pueden usar los módulos que declaren `shopping` como dependencia (obligatoria u opcional).

Dos lecturas más (D5 de #9, para elegir lista y marcar «Ya en la lista» en `meals`), con la **misma autorización** que `AddItems` (403 si el actor no es miembro o el módulo está desactivado):

```go
svc.Lists(app, householdID, actorID)               // → []shopping.List{ID, Name, IsDefault}, por posición
svc.PendingItems(app, householdID, listID, actorID) // → []shopping.PendingItem{ID, Name, Quantity, Unit}
```

- `Lists` devuelve las listas de la casa ordenadas por posición; nunca crea «Súper».
- `PendingItems` devuelve los productos sin marcar de una lista de la casa (`""` = la lista por defecto; vacío si aún no existe), por orden de creación; 400 «Esa lista no existe en esta casa.» si la lista es de otra casa. Solo lectura.

Pruebas en `server/internal/modules/shopping/service_reads_test.go` (actor de otra casa, usuario trampa, admin sin membership, módulo desactivado, lista de otra casa).

## Actividad (D5: solo resúmenes)

En la misma transacción que el cambio, `module_id = "shopping"`:

| Acción | Cuándo | Resumen |
|---|---|---|
| `list_created` | crear una lista | "Ha creado la lista «Farmacia»" |
| `list_deleted` | borrar una lista (y sus productos) | "Ha borrado la lista «Farmacia»" |
| `checked_cleared` | vaciar marcados (si había alguno) | "Ha vaciado los marcados de «Súper» (12 productos)" |
| `items_added` | `shopping.Service.AddItems` con origen receta | "Ha añadido 8 productos a «Súper» desde una receta" |

Añadir, editar, marcar o borrar productos sueltos no deja evento. Los resúmenes solo llevan el nombre de la lista y números.

## Sincronización y conflictos

Los productos se cambian solo por `POST …/sync` (contrato completo en [ARCHITECTURE §7.1](../ARCHITECTURE.md#71-contrato-de-sincronización-post-apimshoppinghouseholdshouseholdidsync)). Resumen de las reglas:

- **Sin duplicados.** El id del producto y el de cada operación los genera el cliente; reenviar una operación o crear dos veces el mismo id no tiene efecto (`already_applied`), también si la misma operación llega dos veces a la vez. Un lote cortado a medias se reenvía sin riesgo.
- **Id de otra casa.** Crear con el id de un producto de otra casa responde exactamente igual que un id mal formado («El identificador del producto no es válido.», sin datos). Que el id ya esté en uso sigue distinguiéndose de un id libre (que se crea); es un riesgo aceptado: los ids son aleatorios de 15 caracteres, no se pueden enumerar y no se filtra nada del producto.
- **Último en escribir gana por campo**, en orden de llegada al servidor (nunca por el reloj del móvil): dos ediciones de campos distintos se combinan; del mismo campo gana la última en llegar.
- **Marcado gana sobre desmarcado no visto.** Si uno marca y otro, sin haberlo visto, desmarca, queda marcado. Un desmarcado hecho después de ver el marcado sí se aplica.
- **Borrado gana sobre edición (D1).** La edición de un producto ya borrado se rechaza y la web avisa «Ana borró «leche»».
- **Rechazos** (validación, lista de otra casa…): la operación sale de la cola con un aviso visible; nunca bloquea la cola ni se pierde en silencio.

Comprobado en e2e: los dos miembros sin conexión, uno marca «Leche» y el otro edita su nota; al volver la red, el producto queda marcado y con la nota nueva en el servidor y en los dos dispositivos.

## Web

Pantalla `/h/{casa}/shopping` y widget del panel, mobile-first a 375 px (objetivos táctiles de al menos 44 px):

- **Lista:** campo «Añadir producto» fijo arriba con sugerencias (D8) y aviso «Ya está en la lista» (D7); pendientes agrupados por categoría en el orden de la casa (D2); «Marcados (n)» al final, tachados, con quién y cuándo los marcó (en la zona horaria de la casa) y «Vaciar marcados» con confirmación. Casilla con nombre accesible («Marcar leche») y anuncio `aria-live` al añadir, marcar, guardar o borrar.
- **Editar producto** (hoja): nombre, cantidad, unidad, categoría, nota y lista; borrar con confirmación.
- **Listas** (hoja): crear, renombrar, ordenar y borrar (D3). **Orden de las categorías** (hoja): subir y bajar con botones. Las dos necesitan conexión.
- **Estados:** carga (esqueleto), vacío («La lista está vacía»), error con «Reintentar», datos, sin conexión (aviso «Sin conexión: los cambios se guardan en este dispositivo…»), pendiente («Sin enviar» en cada producto y «3 cambios sin enviar» arriba, con icono y texto, no solo color), «Todo guardado», dispositivo sin almacenamiento (aviso) y acceso perdido («Ya no tienes acceso a esta lista»).
- **Widget (D6):** pendientes de «Súper», cambios sin enviar, añadir rápido y «Abrir la lista»; también sin conexión.

## Sin conexión (patrón offline)

Es el módulo de referencia para cualquier módulo que tenga que funcionar sin red:

- **Datos locales:** una base IndexedDB (Dexie) por usuario y casa (`hub-shopping-<usuario>-<casa>`) con listas, productos (copia del servidor y lo que se ve), cola de cambios (outbox), sugerencias, orden de categorías y avisos. TanStack Query lee de ahí (`moduleKey(casa, "shopping", "local")`). Si el navegador no deja guardar (modo privado o sin espacio), se avisa y funciona en memoria, solo con conexión.
- **Outbox:** cada cambio de un producto (añadir, editar, marcar, borrar) se guarda en la base y en la cola en la misma transacción y se ve al instante con «Sin enviar». La cola se envía en orden y en lotes de 100 al abrir, al volver la red (evento `online`) y al reconectar el tiempo real; los fallos de red, 429 y 5xx se reintentan con espera creciente (2 s, 4 s… hasta 60 s). Al vaciarse la cola se recarga todo del servidor.
- **Persistencia:** la cola sobrevive a recargar o cerrar la app mientras no se cierre sesión (e2e: con el envío bloqueado, recargar mantiene el producto y «1 cambio sin enviar»; al volver la red se envía una sola vez).
- **Vaciar marcados:** con conexión y sin cambios en cola usa la ruta del servidor (deja la actividad); si no, encola el borrado de los marcados de esa lista.
- **Listas y orden de categorías:** solo con conexión (API de registros y `PUT …/category-order`).
- **Service worker:** solo guarda el shell de la app, nunca respuestas de `/api` (sin caché en tiempo de ejecución en `web/src/sw.ts`; lo prueba `pwa-config.test.ts`). Los datos sin conexión viven solo en Dexie.
- **Límite actual:** la app tiene que abrirse con conexión. Una vez abierta se puede seguir usando sin red (la lista, el panel y la navegación entre ambos). Si se recarga o se abre **en frío sin red**, el shell del núcleo no puede cargar la casa (la pide al servidor) y muestra «Sin conexión» con «Reintentar» en lugar de la lista; los cambios pendientes siguen guardados y se envían al volver la red. Abrir la lista en frío sin red requiere que el núcleo guarde la casa en el dispositivo (pendiente de issue propia).

## Tiempo real

Con conexión, la web se suscribe a `shopping_items` y `shopping_lists` de la casa; las reglas de lista de PocketBase filtran cada evento (otra casa no recibe nada). Un evento antiguo no pisa uno más nuevo (`rev`). Al reconectar se envía la cola y se recarga todo, por si se perdieron eventos. La suscripción se cancela al salir de la casa o cerrar sesión. En e2e, lo que un miembro añade, marca, edita o borra aparece en el otro en segundos (el test admite hasta 10 s).

## Higiene de datos en el dispositivo

- **Cerrar sesión:** con cambios sin enviar se pide confirmación (D10: «Tienes 1 cambio sin enviar; si cierras sesión se perderán») y después se borran todas las bases de ese usuario (también donde el navegador no permite listarlas) junto con el resto de datos locales del núcleo. La siguiente persona que entra en el mismo navegador empieza sin nada.
- **Expulsión o módulo desactivado:** un 403 de `/api/m` borra la base de esa casa y la pantalla explica por qué.
- **Otra casa:** usa otra base y otras claves de caché; una persona de otra casa no ve la lista ni por URL ni por la API, y su `sync` responde 403.

## Push

Aviso «Cambios en la lista de la compra» (E8, #141), tipo `shopping.items_added`, **desactivado por defecto**: cada persona lo enciende en «Avisos». Solo a través del núcleo `notify` (`server/internal/modules/shopping/push.go`).

- **Qué avisa (D9):** solo las altas de productos (`OnRecordAfterCreateSuccess` de `shopping_items`, tanto por `sync` como por `shopping.Service.AddItems`, así que **las altas desde `meals` cuentan**, a nombre de quien manda el menú). Marcar y borrar no avisan.
- **Para quién:** el resto de la casa; **quien añade no recibe nada** y cada persona solo cuenta lo que añaden los demás.
- **Agrupado:** grupo `shopping:<casa>`; el núcleo suma en el aviso pendiente de cada persona y lo envía tras 2 min sin altas y **como mucho uno cada 30 min por persona y casa**. Caduca a las 2 h (D6). `Tag` y `Topic` `shopping-<casa>`: el móvil sustituye el aviso anterior.
- **Texto** (análisis §6, D10): título «Casa Pérez · Compra»; cuerpo «Ana ha añadido 4 cosas a Compra semanal» o «Ana y Luis han añadido 6 cosas» (con tres o más personas, «Ana, Luis y 1 más»). Nombre = apodo en la casa o, si no hay, el de la cuenta (nunca el email). La lista solo se nombra si todo lo agrupado está en la misma. **Nunca nombres de productos.** Abre `/h/<casa>/shopping`.

## Pruebas

- **Go** (`server/internal/modules/shopping/*_test.go`): aislamiento de cada colección (`coretest.AssertIsolation`), módulo desactivado, sincronización (idempotencia, conflictos, D1), realtime sin fuga a otra casa, `shopping.Service` y actividad.
- **Vitest** (`web/src/modules/shopping/*.test.ts(x)`): modelo, motor de sincronización (outbox, reintentos, rechazos, realtime) y pantallas con sus estados.
- **Playwright** (`web/e2e/shopping.spec.ts`, a 375 px contra el servidor real con datos semilla: una casa con `shopping`, dos miembros y una persona de otra casa):

| Prueba | Qué demuestra |
|---|---|
| sin conexión | añadir, editar, marcar y borrar (también desde el widget) quedan «Sin enviar»; al volver la red el servidor tiene exactamente esos cambios, sin duplicados, y el indicador desaparece |
| cola y recarga | la cola guardada en el dispositivo sobrevive a recargar y se envía una sola vez |
| tiempo real | dos miembros ven en segundos lo que el otro añade, marca, edita o borra |
| conflicto | uno marca y otro edita la nota sin conexión: queda marcado y con la nota |
| 375 px y 200 productos | sin desbordamiento horizontal, objetivos de 44 px y marcar responde al momento |
| higiene | cerrar sesión con cambios pendientes avisa y borra la lista; la siguiente persona (de otra casa) no ve nada, ni por URL ni por la API |

## Fuera de alcance

Avisos push al marcar o borrar (D9 de E8), precios o presupuesto, fotos, compartir listas entre casas, catálogos o scraping de supermercados, fusión automática de duplicados (D7), generación desde recetas (E7, que usará `shopping.Service`), listas y orden de categorías sin conexión, y abrir la app en frío sin red (depende del núcleo, ver «Límite actual»).
