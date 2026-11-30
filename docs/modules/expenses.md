# Gastos de la casa (`expenses`)

Registro e informe de lo que gasta la casa, por mes y por categoría. **No es una cuenta de deudas**: no hay repartos, balances ni liquidaciones; nadie le debe nada a nadie. Sin dependencias. Código en `server/internal/modules/expenses/` (servidor) y `web/src/modules/expenses/` (web). Construido en la épica #8 (E6): servidor #87, web #88, e2e y documentación #89. Decisiones D1–D11 de #8, todas según la recomendación (gate 2, 30/11/2026):

| | Decisión |
|---|---|
| D1 | «Pagado por» opcional (por defecto quien lo apunta en la web; se puede dejar «Sin indicar»). Solo informativo. Quién lo apuntó y quién lo editó por última vez se guardan siempre. |
| D2 | Categorías por defecto con icono; cualquier miembro crea, renombra, cambia el icono, ordena y borra. «Otros» no se borra. Al borrar una categoría, sus gastos pasan a otra («Otros» por defecto); nunca se borran gastos. |
| D3 | Informe del mes (total, mes anterior, por categoría y por persona) y del año (12 meses y por categoría). |
| D4 | Exportar a CSV el mes o el año. |
| D5–D8 | Sin gastos recurrentes, ingresos, presupuestos ni modo sin conexión. |
| D9 | Widget del panel: gastado este mes, categoría con más gasto y «Añadir gasto». |
| D10 | Un evento de actividad al **añadir** un gasto, sin importe ni descripción. |
| D11 | Moneda de la casa, sin conversiones. |

## Datos

Las dos colecciones llevan `household` (relación obligatoria, `cascadeDelete`) e índices que empiezan por `household`. Fechas en UTC.

**`expense_categories`** — categorías de la casa.

| Campo | Tipo | Notas |
|---|---|---|
| `name` | texto | 1–40 caracteres (sin espacios alrededor), sin caracteres de control; **único por casa sin distinguir mayúsculas** (también con tildes: «Óptica» = «óptica») |
| `icon` | texto | emoji opcional, máx. 16 caracteres |
| `order` | entero | 0–10000, orden en la web |
| `is_default` | bool | marca «Otros»; solo lo pone el backend; una por casa (índice único parcial) |
| `created` / `updated` | fecha | automáticas |

Categorías por defecto, en este orden: 🛒 Supermercado, 🏠 Vivienda, 💡 Suministros, 🚗 Transporte, 🍽️ Restaurantes, 🎉 Ocio, 💊 Salud, 👕 Ropa, 🎁 Regalos y 📦 Otros (`is_default`). Se crean en la misma transacción al activar el módulo. Es idempotente: una casa sin categorías recibe todas; una que ya tiene alguna pero no «Otros» recibe solo «Otros» (si ya hay una categoría llamada así, se marca como la de por defecto). Las categorías borradas a propósito no vuelven. «Otros» se repone también en el primer uso (`GET …/report` y `DELETE …/categories/{id}`).

**`expense_entries`** — cada gasto.

| Campo | Tipo | Notas |
|---|---|---|
| `amount` | entero | **céntimos** de la moneda de la casa, de 1 a 99.999.999 (999.999,99). Nunca decimales. |
| `date` | fecha | UTC. La web envía las 12:00 del día elegido en la zona horaria de la casa. Entre el 1/1/2000 y un año vista (se comprueba al crear y al cambiar la fecha). |
| `category` | relación a `expense_categories` | obligatoria, de la **misma casa** |
| `description` | texto | 1–120 caracteres (sin espacios alrededor), sin caracteres de control |
| `paid_by` | relación a `users` | opcional («Sin indicar»); al ponerla o cambiarla, debe ser miembro de la casa |
| `created_by` | relación a `users` | la pone el servidor con quien crea; **inmutable**; lo que mande el cliente se ignora |
| `updated_by` | relación a `users` | la pone el servidor con quien crea o edita |
| `created` / `updated` | fecha | automáticas |

Un miembro que sale de la casa conserva sus gastos: siguen contando en el informe por su id y se pueden editar (la comprobación de `paid_by` solo se hace si cambia). Si se borra la cuenta, `paid_by`, `created_by` y `updated_by` se vacían y el gasto pasa a «Sin indicar».

**Devoluciones:** no hay importes negativos; se corrige editando o borrando el gasto.

## Permisos

Todas las reglas parten de `rules.ModuleMember("household", "expenses")`: miembro de la casa **y** módulo activo. Con el módulo desactivado nadie lee ni cambia nada (ni por `/api/collections` ni por `/api/m`), pero los datos se conservan y vuelven al reactivarlo. **Cualquier miembro** crea, edita y borra cualquier gasto y cualquier categoría.

| Colección | Leer (API y realtime) | Escribir por la API de registros |
|---|---|---|
| `expense_categories` | miembros | crear, renombrar, cambiar icono y orden; `household` e `is_default` no cambian; «Otros» no se borra; una categoría **con gastos** no se borra por aquí (400), solo con la ruta del módulo |
| `expense_entries` | miembros | crear, editar y borrar; `household` no cambia (tampoco a otra casa del mismo usuario) |

Además, hooks del modelo validan, venga de donde venga el cambio: importe, descripción, fecha, categoría de la misma casa, `paid_by` miembro y que `household` y `created_by` no cambien (400). Al borrar una categoría, venga de donde venga el borrado, un hook abre una transacción en la que cuenta sus gastos y, si no tiene, la borra. Como las escrituras se hacen de una en una, ningún gasto puede crearse entre el recuento y el borrado: borrar una categoría nunca borra un gasto, ni siquiera si se crea uno a la vez. La comprobación solo se omite cuando la categoría se borra porque se ha borrado su casa (y entonces sus gastos se borran también).

## API

Lectura y escritura de categorías y gastos con la API de registros (`/api/collections/expense_categories/records`, `/api/collections/expense_entries/records`, filtrando por `household` y, para un mes, por `date` entre los límites del mes en la zona de la casa). Una petición no permitida por las reglas responde 400 al crear y 404 al ver, editar o borrar. Errores de validación: 400 con mensaje en español, p. ej.:

- «El importe debe ser mayor que 0.» · «El importe debe ser un número entero de céntimos.» · «El importe no puede superar 999.999,99.»
- «La descripción es obligatoria.» · «La descripción no puede superar 120 caracteres.»
- «Elige una categoría.» · «La categoría no existe.» (también si es de otra casa)
- «La fecha es obligatoria.» · «La fecha debe estar entre el año 2000 y dentro de un año como máximo.»
- «La persona que pagó debe ser miembro de la casa.»
- «El nombre de la categoría es obligatorio.» · «… no puede superar 40 caracteres.» · «Ya existe una categoría con ese nombre.» · «El orden de la categoría no es válido.» · «El icono no es válido.»
- «La categoría tiene gastos: bórrala desde la app para moverlos a otra categoría.»
- «La casa de un gasto no se puede cambiar.» · «Quién creó un gasto no se puede cambiar.» · «La casa de una categoría no se puede cambiar.»

Rutas propias bajo `/api/m/expenses/households/{householdId}` (`modules.Routes`): sin sesión → 401; sin membership o módulo desactivado → 403; límite de peticiones por persona del núcleo. Solo devuelven datos de la casa de la ruta.

| Método y ruta | Parámetros | Respuesta |
|---|---|---|
| `GET /report` | `month=YYYY-MM` **o** `year=YYYY` (sin ninguno: el mes actual en la zona de la casa) | `Report` (abajo). 400 «El periodo no es válido.» si el formato es incorrecto, el año es anterior a 2000 o se envían los dos |
| `GET /export.csv` | igual que `report` | CSV (abajo), `Content-Disposition: attachment; filename="gastos-2026-11.csv"` (o `gastos-2026.csv`) |
| `DELETE /categories/{categoryId}` | `moveTo=<id>` opcional (por defecto «Otros») | `{ "moved": n }`. Mueve los gastos y borra la categoría en una transacción. 404 «La categoría no existe.» (también si es de otra casa); 400 «La categoría «Otros» no se puede borrar.», «Elige otra categoría a la que mover los gastos.», «La categoría de destino no existe.» |

`Report` (importes en céntimos enteros):

```json
{
  "period": "month", "month": "2026-11", "year": 2026,
  "currency": "EUR", "timezone": "Europe/Madrid",
  "total": 5720, "count": 2, "previousTotal": 305,
  "byCategory": [{ "category": "<id>", "name": "Supermercado", "icon": "🛒", "total": 4520, "count": 1 }],
  "byPerson": [{ "user": "<id>", "total": 4520, "count": 1 }],
  "unassigned": 0
}
```

- `total` = suma de `byCategory` = suma de `byPerson` + `unassigned` (gastos sin «pagado por»).
- `previousTotal`: total del mes (o año) anterior.
- Con `year`: `"period": "year"`, sin `month`, y `months` con los 12 meses (`{ "month": "2026-01", "total", "count" }`); `total` = suma de `months`.
- Listas ordenadas por total de mayor a menor. `byPerson` lleva ids de usuario; la web muestra el apodo del perfil o «Antiguo miembro» si ya no está en la casa.
- Mes o año sin gastos: totales a 0 y listas vacías (`[]`).

**Meses en la zona horaria de la casa.** Un mes va de las 00:00 del día 1 a las 00:00 del día 1 siguiente en la zona de la casa (convertido a UTC para consultar). Un gasto a las 23:30 del 31 de octubre en Madrid cuenta en octubre, también en los días de cambio de hora. Si la casa cambia de zona horaria, los meses se recalculan al leer; los datos guardados (UTC) no cambian. Si cambia de moneda, los importes no se convierten.

**CSV** para hojas de cálculo en español: UTF-8 con BOM, separador `;`, fin de línea CRLF. Columnas `Fecha;Descripción;Categoría;Pagado por;Importe`, ordenadas por fecha. Fecha `DD/MM/AAAA` en la zona de la casa; importe con coma decimal y sin separador de miles (`1234,56`), calculado desde los céntimos sin decimales en coma flotante. «Pagado por»: apodo en la casa o nombre de la cuenta (nunca el email), «Sin indicar» o «Antiguo miembro». Las celdas de texto que empiezan por `=`, `+`, `-`, `@`, tabulador o retorno de carro llevan delante un apóstrofo para que la hoja no las ejecute como fórmula.

## Actividad (D10)

En la misma transacción que el gasto, `module_id = "expenses"`:

| Acción | Cuándo | Resumen |
|---|---|---|
| `expense_created` | crear un gasto | «Ha añadido un gasto en Supermercado» |

Sin importe ni descripción. Editar, borrar y gestionar categorías no dejan evento.

## Web

Módulo `web/src/modules/expenses/` (manifiesto en `module.ts`, registrado en `web/src/modules/index.ts`): icono 💶, ruta `/h/{casa}/expenses`, widget del panel y lugar 20 en la navegación. Sin modo sin conexión (D8): con la red caída se ve el aviso «Sin conexión» con «Reintentar». Fechas en la zona horaria de la casa; importes siempre desde céntimos enteros (`money.ts`: «12,50» ↔ 1250 sin decimales en coma flotante; se muestra con `Intl` en `es-ES` y la moneda de la casa).

Pantalla **Gastos**, con tres secciones y «Añadir gasto» siempre arriba:

- **Gastos**: el mes (‹ › para cambiarlo), su total y los gastos agrupados por día, de más nuevo a más antiguo, de 50 en 50 («Cargar más»). Filtros por categoría y por «Pagado por» (un miembro o «Sin indicar»); con un filtro se ve también su subtotal. Tocar un gasto lo abre para editarlo o borrarlo (con confirmación).
- **Informe**: mes o año (D3) y «Exportar CSV» (D4), que descarga el fichero del periodo a través del servidor. Barras CSS con su importe y porcentaje escritos (nunca solo longitud o color). Si el periodo anterior no tuvo gastos, lo dice en vez de comparar importes.
- **Categorías**: lista en orden con subir/bajar, editar (nombre e icono) y «Nueva categoría». Borrar pide adónde mover sus gastos («Otros» por defecto) y anuncia cuántos se han movido; «Otros» explica que no se puede borrar.

Formulario de gasto (hoja inferior): importe (acepta «12,50», «12.5» y «1.234,56»), descripción, categoría (la primera por defecto), fecha (hoy en la zona de la casa; se envían las 12:00 de ese día en UTC) y «Pagado por» (quien apunta por defecto; «Sin indicar»; «Antiguo miembro» si quien pagó ya no está). Errores de validación y del servidor en línea, en español.

| Estado | Gastos | Informe | Categorías | Widget |
|---|---|---|---|---|
| Carga | esqueleto «Cargando gastos…» | «Cargando informe…» | «Cargando categorías…» | esqueleto |
| Vacío | «Aún no hay gastos en {mes}» con «Añadir el primer gasto» (sin tarjeta de total a cero); con filtros, «No hay gastos de…» con «Quitar filtros» | «No hay gastos en {periodo}» | «Aún no hay categorías» | «Aún no hay gastos este mes» |
| Error esperado (sin conexión, 403) | un solo aviso con «Reintentar» (recarga la lista y el total) | aviso con «Reintentar» | aviso con «Reintentar» | aviso con «Reintentar» |
| Error inesperado | `ErrorBoundary` | `ErrorBoundary` | `ErrorBoundary` | `ErrorBoundary` del widget |

Un 403 (te han quitado de la casa o se ha desactivado el módulo) se explica en el aviso. Todo lo del módulo vive en la caché bajo su casa y la página se reinicia al cambiar de casa (mes, filtros y formulario no pasan de una a otra). Guardar o borrar se anuncia con una región `aria-live`. Diseño a 375 px con objetivos táctiles de 44 px o más.

## Pruebas

**Servidor** (`server/internal/modules/expenses/*_test.go`):

- **Aislamiento** (`coretest.AssertIsolation`) de `expense_categories` y `expense_entries`: listar, ver, crear, editar, borrar y mover entre casas, con el caso trampa de un usuario de dos casas.
- Módulo desactivado (API genérica y rutas) y datos intactos al reactivar; rutas con 401/403; informe y CSV con datos en dos casas.
- Categoría de otra casa y `paid_by` ajeno rechazados; importes (tabla: 0, negativo, decimal, máximo); autoría (`created_by` no falsificable, `updated_by`); actividad.
- Categorías por defecto sin duplicados; borrado moviendo gastos; «Otros» no se borra; borrado de una casa en cascada.
- Informe: sumas exactas, bordes de mes y cambios de hora en Europe/Madrid, año; CSV exacto con escapado.

**Web** (`web/src/modules/expenses/*.test.ts(x)`, Vitest): importes texto ↔ céntimos y formato; meses en la zona de la casa; estados de carga, vacío, error y datos de cada sección y del widget; filtros; alta, edición y borrado; categorías (crear, renombrar, ordenar, borrar moviendo gastos); CSV; cambio de casa.

**De punta a punta** (`web/e2e/expenses.spec.ts`, Playwright a 375 px con dos miembros de una casa y una persona de otra): A apunta gastos, B los ve, edita y borra y el informe del mes cuadra con lo que se ve; crear una categoría y borrarla moviendo sus gastos a «Otros»; widget del panel con el total del mes y «Añadir gasto»; el CSV descargado trae solo los gastos de esa casa; quien es de otra casa no ve ni abre nada (pantalla y API) y con el módulo desactivado no hay pantalla, widget ni API, y los datos vuelven al reactivarlo.

## Fuera de alcance

Reparto y deudas, liquidaciones, ingresos, presupuestos, gastos recurrentes, sin conexión, push, tickets o fotos, banca y varias monedas en una casa.
