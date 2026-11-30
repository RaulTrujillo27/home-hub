# Menú semanal y recetas (`meals`)

> **Terminado (épica #9, E7; fases #110, #112 y #113).** Servidor, web, widget y pruebas e2e. **Cambio de alcance del propietario (30/11/2026): sin fotos y sin importar desde una web** (ver «Fuera de alcance»).

Recetario de la casa (raciones, tiempo, ingredientes, pasos y etiquetas), **menú semanal** (comida y cena de cada día, con una receta o un texto libre como «Sobras») y **«Mandar a la compra»**: los ingredientes del menú, escalados y juntados, van a la lista de la compra. **Depende de `shopping`** y solo usa su interfaz pública `shopping.Service`. Código en `server/internal/modules/meals/`. Épica #9 (E7), decisiones D1–D14 aprobadas según la recomendación (gate 2, 30/11/2026), salvo D1 (fotos) y D10 (importar desde una web), retiradas por el propietario el mismo día (no hay fotos ni importación; `source_url` es solo un enlace de texto):

| | Decisión |
|---|---|
| D1 | ~~Fotos de las recetas~~ — **retirada** (30/11/2026): las recetas no tienen foto (VM pequeña, disco). |
| D2 | Ingredientes como líneas de texto (el texto nunca se pierde); el servidor lee cantidad, unidad y nombre en lo posible; corregibles a mano; sin conversiones. |
| D3 | Escalado por raciones: raciones del plato ÷ raciones de la receta. Al mandar a la compra, lo que va por unidades se redondea hacia arriba. |
| D4 | Se juntan las líneas con el mismo nombre (sin mayúsculas ni tildes) y la misma unidad; nota «Para: …»; lo pendiente en la lista sale como «Ya en la lista»; máximo 14 días y 100 productos. |
| D5 | Lista de destino a elegir («Súper» por defecto), con dos lecturas nuevas en `shopping.Service`. |
| D6 | Cualquier miembro crea, edita y borra recetas y platos. |
| D7 | Comida y Cena por día, hasta 4 platos por hueco; semana de lunes a domingo en la zona de la casa. |
| D8 | «Copiar semana anterior» rellena solo los huecos vacíos. |
| D9 | Hasta 10 etiquetas libres por receta, con sugerencias de la casa. |
| D10 | ~~Importar desde una web~~ — **retirada** (30/11/2026; #111 descartada). |
| D11 | Sin modo sin conexión. |
| D12 | Widget «Hoy se come» en el panel. |
| D13 | Un evento de actividad al añadir una receta, sin título. |
| D14 | Borrar una receta usada en el menú deja esos platos como texto libre con su título. |

## Datos

Las dos colecciones llevan `household` (relación obligatoria, `cascadeDelete`) e índices que empiezan por `household`. `created_by` y `updated_by` los pone el servidor (lo que mande el cliente se ignora); `household` y `created_by` no cambian nunca.

**`meals_recipes`** — recetario de la casa. Máximo **2000 recetas por casa** (400 «Esta casa ya tiene el máximo de 2000 recetas.», comprobado dentro de la transacción). Los campos JSON se rechazan antes de leerlos si superan su tamaño (`ingredients` 256 KiB, `steps` 1 MiB, `tags` 4000 bytes).

| Campo | Tipo | Notas |
|---|---|---|
| `title` | texto | 1–100, sin caracteres de control |
| `servings` | entero | raciones base, 1–50 |
| `total_minutes` | entero | opcional, 0–1440 |
| `ingredients` | json | `[{text, quantity, unit, name}]`, máx. 100 (ver «Ingredientes») |
| `steps` | json | `["paso", …]`, máx. 50, cada uno hasta 2000 caracteres (se permiten saltos de línea; los vacíos se quitan) |
| `tags` | json | `["etiqueta", …]`, máx. 10, cada una hasta 30; en minúsculas, espacios simples y sin repetir |
| `source_url` | texto | opcional: de dónde salió la receta, pegado por el usuario; solo `http`/`https` absoluta, máx. 2000. **El servidor nunca la descarga** |
| `created_by` / `updated_by` | relación a `users` | |

**`meals_menu_entries`** — platos del menú.

| Campo | Tipo | Notas |
|---|---|---|
| `day` | fecha | un día de la casa: **las 12:00 de ese día en la zona de la casa, en UTC** (como `chores` y `expenses`). El cliente puede mandar `"YYYY-MM-DD"` (ese día) o cualquier instante (su día en la zona de la casa). Si la casa cambia de zona, se recalcula al leer |
| `slot` | `lunch` / `dinner` | obligatorio |
| `position` | entero | 0–3; al crear (o al mover a otro día o hueco) el servidor pone la primera libre; máximo 4 platos por hueco |
| `recipe` | relación a `meals_recipes` | opcional; **de la misma casa** («La receta no existe en esta casa.») |
| `text` | texto | 1–60 si no hay receta («Sobras», «Cena fuera»); con receta se vacía |
| `servings` | entero | con receta 1–50 (por defecto las de la receta); sin receta 0–50 (0 = sin indicar) |
| `created_by` / `updated_by` | relación a `users` | |

**Borrar una receta (D14):** en la misma transacción, sus platos pasan a texto libre con el título de la receta (cortado a 60) y conservan día, hueco, posición y raciones; dejan de aportar ingredientes a la compra.

### Ingredientes (D2)

Cada línea se guarda como `{ "text", "quantity", "unit", "name" }`:

- `text` es la línea tal como se escribió (solo se quitan espacios sobrantes; máx. 200). Es lo que se ve y **nunca se pierde**. Las líneas vacías se quitan.
- Si el cliente manda la línea como texto o como objeto **sin `name`**, el servidor la lee: fracciones (`1/2`, `½`, `1 ½`, `1½`, `1 1/2`), decimales con coma o punto (`1,5`), palabras (`un`, `una`, `medio`, `dos`… `diez`, `doce`), rangos (`2-3`, `2 a 3` → **el mayor**) y unidades habituales (`g`, `kg`, `mg`, `ml`, `cl`, `dl`, `l`, `cucharada`, `cucharadita`, `taza`, `vaso`, `ud`, `diente`, `lata`, `sobre`, `paquete`, `bote`, `rebanada`, `loncha`, `hoja`, `rama`, `manojo`, `pieza`, con sus plurales y abreviaturas: `gr`, `cda`, `cdta`…). Quita el «de» que sigue a la unidad, corta el nombre en la primera coma o paréntesis y quita «al gusto», «a gusto», «c/s».
- Medidas vagas («una pizca de sal», «un chorrito de aceite», «un puñado de perejil») y «sal al gusto» quedan **sin cantidad**, solo con el nombre.
- Si no entiende la línea (o la cantidad pasa de 99999, o queda sin nombre, como «200 g»), la línea entera es el nombre, sin cantidad.
- Si el objeto trae `name`, se respetan `quantity` (0–99999, redondeada a 3 decimales; 0 = sin cantidad), `unit` (máx. 20) y `name` (máx. 100): es la **corrección a mano**. Para que el servidor vuelva a leer una línea editada, la web la manda sin `name`.

Ejemplos (tests de tabla en `ingredients_test.go`): «200 g de harina» → 200 · g · harina; «1/2 cebolla» → 0,5 · — · cebolla; «1 ½ vasos de leche» → 1,5 · vaso · leche; «2-3 dientes de ajo» → 3 · diente · ajo; «1,5 kg de patatas» → 1,5 · kg · patatas; «sal al gusto» → sin cantidad · sal; «un chorrito de aceite» → sin cantidad · aceite.

## Permisos

Todas las reglas parten de `rules.ModuleMember("household", "meals")`: miembro de la casa **y** módulo activo. Con el módulo desactivado nadie lee ni cambia recetas ni platos (ni por `/api/collections` ni por `/api/m`); los datos se conservan y reaparecen al reactivarlo. Cualquier miembro crea, edita y borra lo de cualquiera (D6).

| Colección | list / view / create / delete | update |
|---|---|---|
| `meals_recipes` | `ModuleMember` | `ModuleMember` y `household` no cambia |
| `meals_menu_entries` | `ModuleMember` | `ModuleMember` y `household` no cambia |

Hooks (se aplican venga de donde venga el cambio): un plato solo apunta a una receta de su casa; un plato tiene receta o texto; límites y normalización de campos; `household` y `created_by` inmutables.

**Dependencia de `shopping`.** `Dependencies()` = `["shopping"]`: activar `meals` activa `shopping` en la misma transacción y no se puede desactivar `shopping` mientras `meals` esté activo (núcleo). `meals` no importa nada interno de `shopping` ni lee sus colecciones: solo `shopping.Service` (`AddItems`, `Lists`, `PendingItems`); lo comprueba `TestMealsUsesOnlyShoppingService`.

## API

Recetas y platos con la API de registros (`/api/collections/meals_recipes/records`, `/api/collections/meals_menu_entries/records`, filtrando por `household="<id>"`). Una petición no permitida responde 400 al crear y 404 al ver, editar o borrar. Búsqueda de recetas en la web con filtros de PocketBase sobre `title`, `ingredients` y `tags`.

Rutas propias bajo `/api/m/meals/households/{householdId}` (`modules.Routes`): sin sesión → 401; sin membership o módulo desactivado → 403; límite de 120 peticiones/minuto por persona. Siempre trabajan solo con los datos de la casa de la ruta.

| Método y ruta | Cuerpo / parámetros | Respuesta |
|---|---|---|
| `GET /tags` | — | `{ "tags": ["cuchara", …] }`: las de las recetas de la casa (solo lee la columna `tags`), más usadas primero (máx. 50) |
| `POST /menu/copy-week` | `{ "week": "YYYY-MM-DD" }` (cualquier día de la semana destino) | `{ "copied": n, "week": "<lunes>" }`. Copia los platos de la semana anterior (lunes a domingo, zona de la casa) **solo en los huecos (día + comida/cena) vacíos** (D8). 400 «La semana no es válida.» |
| `GET /shopping-preview?from=&to=&list=` | `from`, `to` `YYYY-MM-DD` (incluidos; por defecto la semana actual); `list` opcional (`""` = «Súper») | `{ from, to, list: {id, name, is_default} \| null, lists: [...], items: [ShoppingLine], max_items: 100 }`. 400 «El periodo no es válido.», «El periodo debe ser de 1 a 14 días.», «Esa lista no existe en esta casa.» |
| `POST /send-to-shopping` | `{ "list": "<id>" \| "", "items": [{ name, quantity, unit, note }] }` (máx. 100) | `{ "added": n, "list": {id, name, is_default} }`. Usa `shopping.Service.AddItems` (productos con `source = "recipe"`, `source_ref = "meals"`; `shopping` registra «Ha añadido n productos a «Súper» desde una receta»). 400 «No hay productos que añadir.», «Se pueden mandar como máximo 100 productos a la vez; acorta el periodo.», «Esa lista no existe en esta casa.», «Producto n: …» |

`ShoppingLine`: `{ key, name, quantity (número o null), unit, note ("Para: Lentejas, Cocido"), recipes: [ids], in_list }`. La web marca todo salvo lo que tiene `in_list = true` («Ya en la lista») y manda solo lo marcado.

### Escalado y agregado (D3, D4)

- Solo aportan los platos **con receta** del rango; los de texto libre no aportan nada.
- Cada cantidad se multiplica por **raciones del plato ÷ raciones de la receta** (1 si falta alguna) con aritmética racional **exacta** (`math/big.Rat`, a partir de la cantidad guardada en milésimas) y se suma exacta.
- Se juntan las líneas con el **mismo nombre normalizado** (minúsculas, sin tildes —á, é, í, ó, ú, ü…; la ñ se mantiene—, espacios simples) **y la misma unidad**. Unidades distintas, líneas distintas («harina 200 g» y «harina 1 taza»); **sin conversiones**. Singular y plural son productos distintos («cebolla» / «cebollas»). Las líneas sin cantidad del mismo nombre se juntan en una sola sin cantidad (aparte de la que tenga cantidad).
- **Regla de redondeo** (una sola vez, al final): lo que va por unidades (sin unidad, `ud`, `diente`, `lata`, `sobre`, `paquete`, `bote`, `rebanada`, `loncha`, `hoja`, `rama`, `manojo`, `pieza`) se **redondea hacia arriba** al entero; el resto, **a 2 decimales, mitad hacia arriba**; como mucho 99999. Las cantidades leídas con fracción periódica se guardan con 3 decimales («1/3» → 0,333), así que ⅓ de taza × 3 = 0,999 → 1,00.
- El nombre es la primera forma encontrada (en orden de día, comida y posición); la nota lista las recetas en ese orden («Para: …», máx. 300). Orden de las líneas: nombre normalizado, unidad, con cantidad antes que sin ella.
- «Ya en la lista»: el nombre normalizado coincide con un producto **pendiente** de la lista elegida (cualquier unidad). Mandar dos veces la misma semana no duplica si el usuario respeta lo desmarcado.

## Actividad (D13)

| Acción | Cuándo | Resumen |
|---|---|---|
| `recipe_created` | crear una receta (misma transacción) | «Ha añadido una receta» (sin título) |

Editar o borrar recetas y planificar el menú no dejan evento. El envío a la compra lo registra `shopping` (`items_added`).

## Web (`web/src/modules/meals/`)

Mobile-first (375 px), objetivos táctiles de 44 px, con estados de carga, vacío, error y datos en cada pantalla. Los errores esperados salen en línea; los inesperados van al `ErrorBoundary` global. La lógica está en `hooks.ts`, `api.ts`, `days.ts` y `scale.ts`, no en los componentes. No hay modo sin conexión (D11).

| Ruta | Qué hace |
|---|---|
| `/h/:casa/meals` | Menú de la semana (lunes a domingo, zona de la casa): comida y cena de cada día con hasta 4 platos, navegación entre semanas, «Añadir plato» (receta con raciones o texto libre), editar o quitar, «Copiar semana anterior» y «Mandar a la compra» |
| `/h/:casa/meals/recipes` | Recetario: búsqueda por título o ingrediente, filtro por una etiqueta (sugeridas por la casa), «Nueva receta» |
| `/h/:casa/meals/recipes/:id` | Receta: ingredientes escalados con − / + raciones (solo en pantalla), pasos, etiquetas, «Ver original» si hay `source_url`, «Añadir al menú», editar y borrar (avisa de cuántos platos del menú la usan, D14) |

**Mandar a la compra** (hoja): periodo (la semana visible por defecto, 1 a 14 días), lista de destino si hay varias, ingredientes juntados con una casilla cada uno (todos marcados salvo lo que ya está pendiente en la lista, con la etiqueta «Ya en la lista») y la nota «Para: …». Tras mandar, avisa «n productos añadidos a «Súper».»

**Widget «Hoy se come»** (panel): comida y cena de hoy en la zona de la casa; las recetas son enlaces. Sin nada planificado ofrece «Planificar».

Un enlace de origen solo se muestra si es `http`/`https`, con `rel="noopener noreferrer"`; el navegador nunca lo descarga.

## Pruebas

### Go (`server/internal/modules/meals/*_test.go`)

| Prueba | Qué demuestra |
|---|---|
| `TestMealsRecipesIsolation`, `TestMealsMenuEntriesIsolation` | `coretest.AssertIsolation`: otra casa y el usuario trampa no listan, ven, crean, editan, borran ni mueven; admin sin membership no ve nada |
| `TestMealsDisabledBlocksEverything` | módulo desactivado: nada por API genérica ni `/api/m`; al reactivar, todo intacto |
| `TestMealsRoutesAuth` | rutas: 401 sin sesión, 403 a otra casa (también usuario trampa y admin) |
| `TestRecipeValidation`, `TestRecipeCapPerHousehold`, `TestRecipeJSONSizeBeforeParsing` | límites de campos en español; máximo 2000 recetas por casa; JSON por encima de su tamaño rechazado antes de leerlo |
| `TestMenuEntryValidation` | plato con receta de otra casa (crear y editar) → 400 |
| `TestParseIngredient`, `TestAggregate*` | lectura de ingredientes; escalado, agregado y redondeo |
| `TestCopyWeek*` | solo huecos vacíos; cambio de hora; zona horaria lejana |
| `TestDeleteRecipeUsedInMenu` | D14 |
| `TestShoppingPreview*`, `TestSendToShopping*` | agregado del rango, «Ya en la lista», envío por `shopping.Service`, errores |
| `TestMealsUsesOnlyShoppingService`, `TestMealsDependsOnShopping` | solo `shopping.Service`; dependencia declarada y aplicada |

### Web (Vitest, `web/src/modules/meals/*.test.ts(x)`)

Escalado y formato de cantidades (`scale.test.ts`), días y semanas en la zona de la casa (`days.test.ts`) y las pantallas con sus estados (`meals.test.tsx`): recetario, formulario, receta, menú, hoja de la compra y widget.

### e2e (Playwright, `web/e2e/meals.spec.ts`, 375 px)

Dos miembros de una casa y una persona de otra casa, contra el servidor real y el build de producción:

- crear recetas a mano (etiquetas y `source_url` como texto) y que otro miembro cree otra;
- búsqueda por título e ingrediente y filtro por etiqueta (también combinados);
- planificar hoy una comida con receta y una cena con texto libre;
- «Copiar semana anterior»: solo rellena huecos vacíos y no duplica al repetirlo;
- «Mandar a la compra»: desmarcar un producto, verlos en la lista de la compra, reenviar y que lo ya pendiente salga como «Ya en la lista» sin duplicados;
- borrar una receta usada en el menú: los platos quedan como texto con su título y dejan de aportar ingredientes (D14);
- widget del panel con el menú de hoy;
- aislamiento: otra casa no ve recetas ni menú (pantalla y API: listar, ver, crear, editar, borrar y rutas del módulo); con el módulo desactivado no hay pantalla, widget ni API, y al reactivarlo vuelven los datos.

## Fuera de alcance

**Fotos de las recetas e importar desde una web** (decisión del propietario, 30/11/2026: VM pequeña, disco; #111 y #114 descartadas), aviso de alérgenos, conversión de unidades, singular/plural, información nutricional, desayunos y meriendas, sugerencias automáticas, IA, compartir recetas entre casas, modo sin conexión y push.
