# Arquitectura y plan de implementación

Complementa a `PRODUCT.md` (qué) y `WORKFLOW.md` (cómo trabajamos). Aquí está el **cómo técnico** y el **orden de construcción**. Las decisiones del stack vienen de `CLAUDE.md` y no se cambian sin una issue `type:tech-debt`.

---

## 1. Vista general

```
                ┌───────────────────────────── un único binario Go (Docker) ─────────────────────────────┐
 PWA (navegador) │                                                                                         │
 App Capacitor ──┼─HTTPS─► PocketBase (framework)                                                          │
  (Android/iOS)  │          ├─ /api/collections/*    CRUD con API rules (aislamiento por casa)             │
                 │          ├─ /api/realtime         suscripciones SSE (lista de la compra en vivo)        │
                 │          ├─ /api/hub/*            rutas del núcleo: join, invitaciones, admin            │
                 │          ├─ /api/m/<module>/*     rutas propias de cada módulo                           │
                 │          ├─ /*                    web/dist embebido (embed.FS) + fallback SPA            │
                 │          └─ SQLite (pb_data/)  ──► backup programado a S3 (R2/B2)                        │
                 │       internal/platform/safehttp ──► URLs externas (import de recetas)                   │
                 │       webpush-go ──► servicios push del navegador · (FCM para nativo, más adelante)      │
                 └─────────────────────────────────────────────────────────────────────────────────────────┘
 Exposición pública: Tailscale Funnel (https://<host>.ts.net), sin dominio ni puertos abiertos.
 Opcional: contenedor llama.cpp (asistente) en una red Docker interna sin Internet, solo para el hub.
```

**Por qué así:** un solo proceso y un solo fichero de datos, sin coste y con poco mantenimiento. PocketBase ya trae auth, reglas por fila, realtime, ficheros, emails, backups y rate limiting. Lo usamos como **librería**: todo el esquema está en migraciones Go versionadas, no se toca desde el panel.

## 2. Herramientas

| Área | Herramienta | Uso |
|---|---|---|
| Backend | Go ≥ 1.23, `github.com/pocketbase/pocketbase` (versión fijada en `go.mod`) | Auth, colecciones, reglas, realtime, migraciones Go, rutas y hooks |
| Push web | `github.com/SherClockHolmes/webpush-go` | Web Push con VAPID (justificar en la PR de E8) |
| Frontend | React 19 + TypeScript + Vite | SPA |
| Routing / datos | TanStack Router (tipado) + TanStack Query | Rutas `/h/:householdId/...`, caché y estados de carga |
| UI | Tailwind CSS + componentes propios en `web/src/ui` | Mobile-first, sin librería de componentes pesada |
| SDK | `pocketbase` (JS oficial) | Auth store, CRUD, realtime |
| Offline | Dexie (IndexedDB) + `vite-plugin-pwa` (Workbox) | Outbox de la lista de la compra, precache del shell |
| Tests | `go test` + `tests.ApiScenario` · Vitest + Testing Library · Playwright | Unitarios, API, componentes, e2e |
| Calidad | `gofmt`, `go vet`, ESLint, `tsc --noEmit` | Ejecutados por `npm run validate` |
| Nativo | Capacitor (`mobile/`) + `@capacitor/push-notifications`, `@capacitor/app` (deep links) | Android APK; iOS si se paga Apple Developer |
| Infra | Docker multi-stage, Docker Compose, Tailscale Funnel, Cloudflare R2 o Backblaze B2 | Despliegue gratis y backups |
| CI | GitHub Actions | `npm run validate` en cada PR |
| Orquestación local | `concurrently` (npm) | `npm run dev` arranca Go + Vite en paralelo y funciona en PowerShell |

## 3. Usuarios, login y alta

Modelo decidido el 28/11/2026: **sin contraseñas, sin auto-registro.** Las cuentas solo las crea el backend cuando el admin (o el owner de una casa) añade un email, o al canjear un código de creación de casa. Se entra con **email + código de un solo uso por correo** (OTP nativo de PocketBase).

### 3.1 Cuentas y sesión
- Colección auth `users` con **`createRule = null`** (registro estándar cerrado), **auth por contraseña desactivada** y **OTP activado** (código de 6 dígitos, caduca a los 10 min). El campo de contraseña interno de PocketBase se rellena con un valor aleatorio que nadie conoce. Las cuentas nacen **verificadas**: si no, el primer login por código las verifica y rota su clave de sesión, cerrando las sesiones abiertas antes (p. ej. con un enlace de acceso de emergencia).
- Login: `requestOTP(email)` → email con el código → `authWithOTP(otpId, code)`. La respuesta de `requestOTP` es igual exista o no el email (sin enumeración; verificarlo con test en la versión fijada de PocketBase).
- **Rate limit** de PocketBase en `requestOTP`, `authWithOTP` y `/api/hub/*`.
- **Topes independientes de la IP** (`internal/core/otp_guard.go`): 5 fallos por código y 10 por usuario en 10 min (reservados antes de validar, también con ráfagas concurrentes), máximo 3 códigos vigentes con rotación y máximo 6 correos por usuario en 10 min. **Riesgo residual aceptado:** quien conozca un email puede impedir temporalmente el login de esa persona (ventanas de 10 min). Mitigación: el enlace de acceso de emergencia del admin (§3.5). Diferencia de latencia entre email real e inexistente: asumida (rate limit). Seguimiento en la issue de mitigaciones.
- Sesión: duración del token de 30 días y `authRefresh` al abrir la app → en la práctica se pide el código pocas veces. El SDK JS guarda el token en su `authStore` (localStorage en la PWA; en Capacitor, opción de `@capacitor/preferences`).
- **Logout** = `authStore.clear()` + `queryClient.clear()` + borrar la base Dexie + limpiar caches del SW con datos de usuario (requisito de `security-reviewer`).
- `platform_role` (`admin | user`) en `users` distingue al admin de plataforma. Los *superusers* de PocketBase quedan solo para operar (panel `/_/`, restaurar), no para la app.
- El primer admin se crea en el arranque si no existe, con `HUB_ADMIN_EMAIL` desde `.env`.

### 3.2 Correo (SMTP)
- Obligatorio desde M1: sin correo no hay login. Proveedor con plan gratuito (Brevo, ~300 emails/día) configurado por variables `SMTP_*`.
- Plantillas en español: código de acceso y bienvenida a una casa (con el enlace a la app).
- Desarrollo: **Mailpit** en Docker captura los correos en `http://localhost:8025` (nada sale a internet). Tests: el mailer de pruebas de PocketBase (`tests.TestMailer`), que permite leer el código en el test.

### 3.3 Camino A — el admin (u owner) añade miembros por email
`POST /api/hub/households` (solo admin de plataforma) → crea la casa.
`POST /api/hub/households/{id}/members  { email, name }` (admin de plataforma u owner de esa casa):
```
1. Normaliza el email (trim + minúsculas).
2. En UNA transacción: si no existe el user, lo crea (name, email, contraseña aleatoria) · crea membership(role=member, added_by).
3. Envía el email de bienvenida con el enlace de la app. Responde también el enlace para poder copiarlo.
```
- Si ya es miembro → 400 "Ya es miembro de esta casa". Añadir a alguien que ya tiene cuenta no revela nada que el que añade no sepa (él ya conoce el email).
- `DELETE /api/hub/households/{id}/members/{userId}`: admin de plataforma u owner; además, cualquier miembro puede quitarse a sí mismo (salir de la casa), salvo el único owner (400). Un owner no puede quitar a otro owner (403): gestionar owners es solo del admin. Quitar a alguien de su última casa no borra su cuenta (la desactiva el admin si quiere).
- `PATCH .../members/{userId}/role`: solo admin de plataforma (nombrar o quitar owner).
- Implementación (`internal/core/households.go`): sin sesión → 401; quien no es admin ni owner de esa casa recibe **el mismo 403** exista o no la casa (no se puede sondear qué casas existen); solo el admin recibe 404 si la casa no existe. La zona horaria se valida con `time.LoadLocation` y la moneda contra una lista cerrada de códigos ISO 4217 (`currencies`). El enlace es `HUB_PUBLIC_URL` (o la URL de la app de PocketBase); si el correo de bienvenida falla, la membership se mantiene y la respuesta lleva `emailSent: false` y un aviso, sin detalles técnicos.

### 3.4 Camino B — código de creación de casa
- `POST /api/hub/admin/household-codes` (solo admin) → genera 32 bytes aleatorios (`crypto/rand`) en base64url, guarda **solo el hash** (sha256), caducidad (por defecto 14 días; `expiresInDays` de 1 a 90), un solo uso. `GET` lista los códigos (estado activo/usado/revocado/caducado, nunca hash ni valor) y `DELETE …/{id}` los revoca (idempotente). El valor en claro se muestra una vez como enlace `<AppLink>/join#<código>` + QR: va en el **fragmento**, que el navegador no envía al servidor (no queda en `_logs`, `Referer` ni backups); el frontend lo lee de `location.hash` y lo manda en el body de `/api/hub/join`.
- `POST /api/hub/join  { code, email, name, household: { name, icon, timezone, currency } }` (público, con rate limit):
```
1. Normaliza el código → sha256 → busca en household_codes por hash.
2. Comprueba: no revocado, no caducado, no usado.     (si falla → 400 genérico "Código no válido")
3. En UNA transacción: user (lo crea si no existe) · household · membership(role=owner) · marca el código usado (used_by, used_at, household).
4. Responde 200 `{ok:true}` sin token: la app pasa directamente a pedir el código OTP de ese email.
   (La marca de uso es un UPDATE condicional `used_at = '' AND NOT revoked AND expires_at > now`: de dos canjes simultáneos solo uno gana.)
```
- Mensajes de error genéricos: no se revela si un email existe ni por qué falla un código.

### 3.5 Enlace de acceso de emergencia (si el correo no llega)
- `POST /api/hub/admin/access-links/{userId}` (solo admin) → token aleatorio, guardado hasheado, un solo uso, caduca en 24 h → enlace `/access#<token>` para mandar por WhatsApp (el token va en el fragmento: el navegador no lo envía, así no llega a `_logs` ni por URL ni por Referer; todas las respuestas llevan `Referrer-Policy: no-referrer`).
- `POST /api/hub/access { token }` (público, rate limit) → valida y consume el token en transacción → responde como un login (token de sesión + record).
- Recuperación del propio admin sin correo: comando del binario `hub access-link <email>`, que imprime el enlace **solo en la consola** del servidor (no en logs).
- Implementación (`internal/core/access_links.go`): crear un enlace borra los no usados de ese usuario; el canje marca `used_at` con un `UPDATE` condicional (un solo ganante) y cualquier fallo responde el mismo 400 "Enlace no válido o caducado". El comando registra `created_by` = el propio usuario. No hay cuentas desactivadas todavía (fuera de E1).

### 3.6 Login con Google (decisión abierta §12.5)
PocketBase trae OAuth2. Recomendación: **posponer**. Si se activa, solo para **vincular** a una cuenta existente: un hook en el auth OAuth2 rechaza la creación de usuarios nuevos, para que el registro siga cerrado.

### 3.7 Roles y permisos
| Acción | Quién |
|---|---|
| Leer datos de la casa / usar módulos | membership de la casa (el admin de plataforma **también** necesita membership para ver contenido) |
| Añadir/quitar miembros, activar módulos, editar datos de la casa, exportar | owner de esa casa o admin de plataforma |
| Crear/borrar casas, nombrar owner, códigos de creación, enlaces de acceso, desactivar cuentas | solo admin de plataforma |

Panel `/admin` (solo lectura, `internal/core/admin.go`): `GET /api/hub/admin/households` (todas las casas, también las vacías, con sus miembros: nombre, email, rol, apodo) y `GET /api/hub/admin/users` (solo nombre, email, fecha de alta y casas con su rol). Solo admin de plataforma (sin sesión → 401, resto → 403), con `Cache-Control: no-store`; no dan acceso al contenido de las casas.

Ningún cambio de membership ni de `role` pasa por la `updateRule` genérica: van por las rutas `/api/hub/...` anteriores, con la lógica en un servicio Go testeado (`internal/core`). En las colecciones núcleo, `createRule`/`updateRule`/`deleteRule` de `memberships`, `households` y `household_codes` son `null` (solo el backend escribe).

## 4. Aislamiento entre casas (lo más crítico)

- Todas las colecciones de módulo tienen `household` (relación obligatoria, `cascadeDelete`).
- Las reglas **no se escriben a mano**: un helper Go las genera y lo usan todos los módulos:
  ```go
  // internal/core/rules
  rules.Member("household")          // list/view/create/update/delete para miembros
  rules.HouseholdOwner("household")  // solo owner de la casa (el admin de plataforma gestiona vía rutas /api/hub)
  ```
  Implementación inicial (alias para forzar **una sola fila** de memberships):
  `@request.auth.id != "" && @collection.memberships:m.household ?= household && @collection.memberships:m.user ?= @request.auth.id`
- Además, en create/update: `@request.body.household` también debe ser una casa del usuario (no puede "mover" un registro a otra casa).
- **Test de matriz obligatorio** para cada colección (helper compartido `coretest.AssertIsolation`): con dos casas A y B y un usuario de B, comprobar que no puede **list / view / create / update / delete** en A, ni mover un registro de B a A. Incluye el caso trampa: un usuario que es miembro de A *y* de otra casa C no debe poder leer B (esto detecta si las dos condiciones se evalúan en filas distintas).
- Si el alias no garantiza la misma fila en la versión de PocketBase fijada, plan B: campo `members` (relación múltiple) en `households`, mantenido por hooks de `memberships`, con regla `household.members.id ?= @request.auth.id`. Se decide en E1 con el test delante.
- **Decisión E1 (fase 1, PocketBase v0.40.6): alias, sin plan B.** Cada `@collection.<nombre>:<alias>` se resuelve como **un único** JOIN de `memberships` reutilizado por todas las condiciones con ese alias, y con `?=` se comparan en la misma fila. Evidencia: `TestMemberRuleIsolation` (`coretest.AssertIsolation`, caso trampa incluido) pasa con `rules.Member`; si se fuerza que `household` y `user` se evalúen en filas distintas (dos alias), fallan 10 casos de la matriz, entre ellos los de la trampa. `rules.Member` usa un segundo alias para `@request.body.household`, de modo que solo se puede mover un registro entre casas propias.

## 5. Módulos enchufables

- **Guía paso a paso para crear un módulo: [`docs/modules/README.md`](modules/README.md).**
- **Backend:** cada módulo implementa `Module { ID(); Dependencies(); Register(app) }` (`internal/modules`). `cmd/hub/main.go` tiene la lista; `modules.RegisterAll` valida ids, duplicados, dependencias inexistentes y ciclos al arrancar (el servidor no arranca y el error nombra los módulos) y entrega al core el catálogo de módulos del binario. Las migraciones del módulo se registran en el `init()` de su paquete.
- **Dependencias opcionales (#161):** un módulo puede implementar además `OptionalDependencies() []string` (`modules.OptionalDependent`): usa el servicio público de esos módulos solo donde estén activos. `RegisterAll` las valida igual (ids registrados, sin ciclos contando ambas clases, ninguna declarada a la vez como obligatoria) y las registra antes; `TestModuleImports` permite importarlas. Activar el módulo **no** las activa y desactivarlas **no** se bloquea. Consulta pública del núcleo: `core.ModuleEnabled(app, householdID, moduleID) (bool, error)` (falso para casas o módulos desconocidos o que ya no están en el binario; no autoriza a nadie). El servicio llamado vuelve a comprobar actor y módulo activo (403).
- **Estado por casa:** colección `household_modules` (`household`, `module_id`, `enabled`, `settings` json; único `household+module_id`). La leen los miembros (`rules.Member`); solo escribe el backend. Una fila con un `module_id` que ya no está en el binario se ignora.
  - `GET /api/hub/households/{id}/modules` (miembros y admin de plataforma) → `{ "items": [{ "id", "dependencies", "enabled", "settings" }] }` con los módulos registrados en orden de dependencias.
  - `PUT /api/hub/households/{id}/modules/{moduleId}` con `{ "enabled": bool }` (owner o admin; idempotente; `moduleId` desconocido → 404) responde la misma lista. En una transacción: al activar, activa también sus dependencias inactivas (D1); al desactivar, se rechaza con 400 si algún módulo activo depende de él, nombrándolos (D2). Cada cambio deja un evento núcleo en la actividad.
- **Rutas de módulo:** solo con `modules.Routes(se, id)`, que devuelve el grupo `/api/m/<id>/households/{householdId}`: sin sesión → 401; sin membership (también admin de plataforma y casa inexistente, mismo mensaje) → 403; módulo desactivado en esa casa → 403.
- **Reglas de colección:** `rules.ModuleMember("household", "<id>")` = `rules.Member` + fila activa de `household_modules` para esa casa y módulo (mismo alias, misma fila; también para la casa destino de un cambio de `household`). Con el módulo desactivado, sus datos no se pueden leer ni cambiar ni por la API genérica `/api/collections/...`, pero **no se borran** y vuelven al reactivarlo (D3). `rules.OwnerOf("household")` es un fragmento para combinar ("owner de la casa").
- **Comunicación entre módulos:** solo mediante interfaces públicas (`shopping.Service`, `calendar.Service`, `chores.Service`). Ningún import de paquetes internos de otro módulo.
- **Frontend:** `web/src/modules/index.ts` lista los manifiestos `HubModule`. El shell monta sus rutas bajo `/h/:householdId/<id>`, pinta el menú según los módulos activos de la casa y compone el panel con sus `Widget`.
- **Actividad:** colección `activity` (`household`, `actor`, `module_id`, `action`, `ref_collection`, `ref_id`, `summary`, `created` en UTC); solo escribe el backend. La ven todos los miembros de la casa: eventos núcleo (`module_id` vacío) y eventos de módulos activos; el historial de un módulo desactivado reaparece al reactivarlo (D4). El core expone `activity.Record(app, household, actor, module, action, ref, summary)` (`internal/core/activity`); los módulos lo llaman desde sus servicios o hooks, dentro de la misma transacción. `summary` (máx. 200 caracteres) solo con datos ya visibles para la casa: nunca tokens, códigos ni emails. Eventos núcleo: `member_added`, `member_removed` (`ref_collection = "users"`), `module_enabled`, `module_disabled` (`ref_collection = "modules"`, `ref_id` = id del módulo). Listado: `GET /api/collections/activity/records?filter=household="<id>"&sort=-created` (paginado).

## 6. Frontend

```
web/src/
  core/        auth (login, join, reset), selector de casa, shell/nav, panel, ajustes de casa, perfiles
  modules/     <id>/module.ts · routes · components · api.ts (queries con householdId en la key) · *.test.tsx
  ui/          Button, Sheet, ListItem, EmptyState, ErrorState, Skeleton, Avatar(color), …
  lib/         pb.ts (cliente único), queryClient, i18n (textos en es, centralizados por módulo)
```
- Rutas públicas: `/login` (email → código), `/join` (camino B, código en `#fragmento`), `/access` (enlace de emergencia, token en `#fragmento`). La web lee el secreto de `location.hash`, lo envía en el body y lo borra con `history.replaceState`. Todo lo demás exige sesión. `/admin` solo para `platform_role = admin`.
- Toda query lleva `householdId` en su key → cambiar de casa no mezcla cachés.
- Cada pantalla: carga · vacío · error · datos (· offline donde aplique), diseñada a 375 px.

## 7. Offline (lista de la compra) y realtime

Construido en la épica E4 (#6, fases #76–#78); detalle funcional, decisiones D1–D10 y pruebas en [`modules/shopping.md`](modules/shopping.md). Es el patrón de referencia para otros módulos con datos sin conexión.

- **Datos locales:** una base Dexie (IndexedDB) **por usuario y casa** (`hub-shopping-<usuario>-<casa>`). La lectura es siempre desde Dexie; TanStack Query la refleja con una clave bajo la casa (`moduleKey(casa, "shopping", "local")`). Sin IndexedDB (modo privado, sin espacio) se avisa y funciona en memoria, solo con conexión.
- **Escrituras → outbox** en Dexie, en la misma transacción que el cambio local, con **ids generados en el cliente** (producto: 15 caracteres como PocketBase; operación: `opId`) → operaciones idempotentes (reenviar o crear dos veces el mismo id no tiene efecto).
- **Envío:** al abrir, al volver la red (evento `online`) y al reconectar el realtime, la cola se envía en orden y en lotes de 100 a `POST …/sync`; red caída, 429 y 5xx se reintentan con espera creciente (2 s → 60 s). Al vaciarse la cola se recarga todo del servidor.
- **Conflictos** (los resuelve el servidor, §7.1): último en escribir gana **por campo** en orden de llegada; marcado gana sobre desmarcado no visto; borrado gana sobre edición (D1). Un rechazo sale de la cola con aviso visible.
- **Realtime:** con conexión, suscripción a `shopping_items` y `shopping_lists`; la regla de lista de cada colección filtra los eventos por casa. Un evento antiguo no pisa uno nuevo (`rev`); al reconectar se re-sincroniza todo.
- **Indicadores:** «Sin enviar» por producto, «N cambios sin enviar» global y aviso «Sin conexión», con texto e icono (no solo color).
- **Service worker** (`web/src/sw.ts`, `injectManifest`): solo precachea el shell y atiende los avisos push; **nunca** guarda respuestas de `/api` ni de `/_` (sin caché en tiempo de ejecución; lo prueba `pwa-config.test.ts`). Los datos sin conexión viven solo en Dexie.
- **Higiene:** cerrar sesión avisa si hay cambios sin enviar (D10) y borra todas las bases del usuario; un 403 de `/api/m` (expulsión, módulo desactivado) borra la base de esa casa.
- **Límite actual:** la app debe abrirse con conexión; después la lista se usa sin red. Una recarga o apertura en frío sin red muestra el «Sin conexión» del shell, porque el layout de la casa pide la casa al servidor (los cambios pendientes se conservan). Cambiarlo es del núcleo y queda para una issue propia.

### 7.1 Contrato de sincronización (`POST /api/m/shopping/households/{householdId}/sync`)

Implementado en `server/internal/modules/shopping/sync.go` (#76); detalle del módulo en [`modules/shopping.md`](modules/shopping.md). Los productos solo se escriben por aquí (y por `shopping.Service`); la API genérica de `shopping_items` es de solo lectura.

**Petición:** `{ "ops": [SyncOp] }`, máximo 100 por lote (más → 400; el cliente agrupa y respeta el límite de 120 peticiones/min).

```jsonc
{ "opId": "k3j…",            // id único de la operación en el cliente: [A-Za-z0-9_-]{8,64}
  "type": "create" | "update" | "delete",
  "id": "abc123…",           // id del producto, generado en cliente: [a-z0-9]{15}
  "baseRev": 4,              // update: última `rev` del producto que vio el cliente
  "fields": { "name": "Leche", "quantity": 1.5, "unit": "l", "category": "dairy_eggs",
              "note": "", "checked": true, "list": "<listId>" } }   // create/update; "list" vacío al crear = Súper
```

**Respuesta 200:** `{ "results": [SyncResult] }`, uno por operación y en el mismo orden:

```jsonc
{ "opId": "k3j…",
  "status": "applied" | "already_applied" | "rejected",
  "reason": "Esa lista no existe en esta casa.",   // si rejected: texto en español para mostrar
  "ignored": ["checked"],                           // campos no aplicados (desmarcado no visto)
  "deleted": true, "deletedBy": "<userId>",         // si el producto ya no existe
  "record": { …estado final del producto… } | null }
```

**Reglas:**
- **Idempotencia.** Cada operación se aplica en su propia transacción junto con su registro en `shopping_sync_ops` (único por casa + usuario + `opId`). Reenviar una operación aplicada → `already_applied` con el estado actual, sin efecto. Un `create` con un id que ya existe en la casa → `already_applied` (nunca duplica). Si el lote se corta a medias, lo aplicado queda aplicado y el cliente reenvía el resto.
- **Último en escribir gana por campo**, en **orden de llegada al servidor** (no se usa el reloj del móvil): cada cambio aplicado sube `rev` y anota en `versions[campo]` la nueva `rev`. Ediciones de campos distintos se combinan; del mismo campo gana la que llega después. Escribir el mismo valor no cuenta como cambio.
- **Marcado gana sobre desmarcado no visto.** Un `checked: false` se ignora (aparece en `ignored`, el resto de campos sí se aplica) si `versions.checked > baseRev`, es decir, si el cliente no había visto el último marcado. Marcar siempre se aplica; `checked_by`/`checked_at` (UTC) los pone el servidor.
- **Borrado gana sobre edición (D1).** Una edición de un producto borrado → `rejected` con `deleted: true` y, si se borró por `sync`, `deletedBy` (para que la web avise "Ana borró «leche»"). Un `create` con el id de un producto borrado no lo resucita. Borrar lo que ya no existe es `applied`.
- **Rechazos por operación**, sin abortar el lote ni bloquear la cola: identificadores inválidos, tipo desconocido, campos desconocidos o de servidor (`household`, `added_by`, `source`, `checked_by`, `rev`…), valores fuera de rango, lista de otra casa, id de producto de otra casa (se responde como inexistente, sin revelar nada) u operación sin cambios. El cliente saca de la cola la operación rechazada y muestra el motivo. Los rechazos no se registran: reenviarlos da el mismo resultado.
- **Errores de petición completa:** 401/403 de `modules.Routes` (sesión, membership, módulo desactivado: el cliente borra los datos locales de esa casa), 400 por cuerpo inválido o más de 100 operaciones. Un error inesperado (500) deja aplicadas las operaciones anteriores; reenviar es seguro.
- **Realtime:** cada cambio aplicado emite el evento de PocketBase de `shopping_items`, filtrado por la regla de lista (solo miembros de la casa con el módulo activo).

## 8. Notificaciones push

1. **Web Push (E8, hecho):** claves VAPID en `.env` (sin ellas, los avisos están desactivados), `push_subscriptions` por usuario y dispositivo, preferencias por tipo de aviso. El núcleo `internal/core/notify` agrupa, deduplica por clave, caduca y envía desde Go (`webpush-go`); las suscripciones caducadas (404/410) se borran. Los módulos solo llaman a `notify` y registran sus tipos: `calendar.event_created`, `calendar.reminder` (cron cada minuto, margen de 15 min), `chores.today` (09:00 locales, recuperable hasta las 12:00) y `shopping.items_added` (agrupado, como mucho uno cada 30 min, apagado por defecto). La web usa un service worker propio (`injectManifest`) que siempre muestra el aviso y solo abre rutas propias. En la pantalla de bloqueo nunca aparecen lugar, notas ni productos. En iOS funciona solo con la PWA instalada (iOS ≥ 16.4). Límites: sin horas de silencio; tablón, menú y gastos no avisan.
2. **Nativo (E9):** `@capacitor/push-notifications` → FCM (gratis; requiere proyecto Firebase) para Android; APNs solo si hay cuenta de Apple. El backend tiene una interfaz `Notifier` con dos implementaciones (webpush, fcm), así los módulos no saben por dónde sale.

## 9. App móvil: estrategia en 3 escalones

| Escalón | Qué | Coste | Cuándo |
|---|---|---|---|
| 1. **PWA instalable** | Manifest + SW + guía "Añadir a pantalla de inicio" en iOS. Offline y push web | 0 € | Desde E2. Es la app de verdad para todos al principio |
| 2. **Android con Capacitor** | `mobile/` envuelve `web/dist`. El SDK apunta a `HUB_PUBLIC_URL`. Deep links (App Links) para `https://<host>/join` (código en el fragmento `#`). Push por FCM. APK firmado distribuido a mano | 0 € (Play Store: pago único opcional) | E9, cuando la lista de la compra esté estable |
| 3. **iOS con Capacitor** | Mismo código. TestFlight/App Store | ~99 $/año Apple Developer | Solo si el propietario decide pagar; si no, en iPhone se usa la PWA |

Requisitos que el código web cumple desde el principio para que Capacitor sea "solo empaquetar":
- URL base de la API configurable (`VITE_API_URL`), sin asumir mismo origen.
- CORS del backend permite el origen de Capacitor (`capacitor://localhost`, `https://localhost`).
- Nada de APIs solo-navegador sin fallback (push, compartir, cámara pasan por una capa `lib/native.ts`).
- Safe areas (`env(safe-area-inset-*)`) y botón atrás de Android.

## 10. Despliegue y operación

Producción (decisión del 29/11/2026): VM Ampere de Oracle Cloud "Always Free" con Docker, sin dominio, URL `https://<máquina>.<tailnet>.ts.net`. Plan B: un VPS pequeño con el mismo compose y la copia. Guía de operación: [`deploy/README.md`](../deploy/README.md).

- **Imagen:** `deploy/Dockerfile` multi-stage y multi-arquitectura (`linux/arm64` + `linux/amd64`): `node` (build web) → `golang` (compilación cruzada con la web embebida, `CGO_ENABLED=0`, `time/tzdata` embebido) → `distroless/static:nonroot`, sin shell. Comprobación de salud con el propio binario (`hub healthcheck`). Bases fijadas por digest.
- **Versiones:** un tag `vX.Y.Z` ejecuta el gate y publica la imagen en `ghcr.io` con `X.Y.Z` y `stable` (`.github/workflows/release.yml`). En cada PR la CI construye las dos arquitecturas sin publicar y prueba la amd64 (`docker.yml`). La VM nunca compila.
- **Compose:** `hub` + sidecar `tailscale` con Funnel declarado en `deploy/tailscale/serve.json` → `http://hub:8090`. El hub **no publica puertos en la IP pública** (solo `127.0.0.1:8090`, para la consola); rootfs de solo lectura, sin capacidades, logs rotados.
- **Proxy de confianza (#14):** `HUB_TRUSTED_PROXY_HEADER=X-Forwarded-For` (lo fija el compose) y se usa la IP **más a la derecha** (`UseLeftmostIP=false`), la que añade Tailscale; lo de la izquierda lo controla el cliente. Así los límites por IP bloquean solo al que los supera aunque falsifique la cabecera, y no a todos. Es seguro porque nadie llega al hub sin pasar por el proxy (sin puertos públicos). En desarrollo va vacía. Se aplica en memoria desde el entorno.
- **Panel técnico solo privado:** con la cabecera `Tailscale-Funnel-Request` (Tailscale la pone en lo que llega por Funnel y la quita si la manda el cliente) o, tras el proxy, con una IP de cliente fuera de rangos privados/Tailscale, el hub responde 404 a `/_/`, `/api/collections/_superusers/…` (por nombre o id), `/api/settings`, `/api/backups`, `/api/logs`, `/api/crons`, y 403 a cualquier petición con sesión de superusuario. Desde el tailnet o la consola de la VM funciona igual que siempre. El primer superusuario se crea solo por consola (`hub superuser upsert`): el hub desactiva el instalador de PocketBase, que imprimiría un enlace con token en los logs, e invalida el de instancias anteriores.
- **Backups:** backup nativo de PocketBase a Backblaze B2, configurado **solo desde el entorno** (`HUB_BACKUP_CRON`, `HUB_BACKUP_MAX_KEEP`, `S3_*`), validado al arrancar y nunca guardado en la base de datos (mismo patrón que SMTP). Diario a las 01:30 UTC, se guardan 14. Tras cada copia: latido opcional a Healthchecks.io por `safehttp` (`/fail` si falla) y marca `pb_data/.hub_state/last_backup_ok` (excluida de la propia copia). `deploy/RESTORE.md` con un ensayo real (fase 3).
- **VM:** `deploy/cloud-init.yaml` instala Docker, actualizaciones de seguridad automáticas, Tailscale y cortafuegos (solo SSH de entrada), y `deploy/vm/install.sh` deja `/opt/hub`, el servicio systemd y `hub-update.timer` (02:00 UTC): actualiza a `stable` solo si hay una copia correcta de menos de 1 h. Volver atrás: `HUB_IMAGE_TAG=X.Y.Z`.
- **Asistente (opcional, #157):** contenedor `assistant-llm` (llama.cpp server fijado por digest) en el perfil `assistant` del compose, apagado por defecto (`COMPOSE_PROFILES=assistant` lo enciende y da al hub `HUB_ASSISTANT_URL`). Red Docker `internal` compartida solo con el hub, sin puertos, sin root, solo lectura, sin capacidades, `mem_limit` 5 GB, `cpu_shares` y `oom_score_adj` para que el hub gane siempre CPU y memoria; el hub no depende de él para arrancar. Modelo en su volumen (`deploy/scripts/fetch-model.sh`: revisión fijada + SHA-256), fuera de la imagen, del repo y de la copia. La actualización nocturna no lo toca. Detalle: [`modules/assistant.md`](modules/assistant.md).
- **Migrar** (plan B) = mismo `compose.yaml` en otra máquina + `.env` + restaurar la copia + reconectar Tailscale con el mismo nombre de máquina.

## 11. Plan de construcción

Orden según dependencias (épicas de `BOOTSTRAP.md`). Cada épica se divide en fases; una PR puede juntar varias fases relacionadas, sin límite de líneas (decisión del propietario, 28/11/2026).

| Hito | Épicas | Resultado visible | Agentes y modelo |
|---|---|---|---|
| **M0 Bootstrap** | — | Repo, workflow, esqueleto que compila, CI verde, backlog en GitHub | Tooling: Sonnet · esqueleto web: Sonnet · esqueleto Go + `safehttp`: Opus |
| **M1 Identidad** | E1 | Login con código por email, el admin crea casas y añade miembros por email, códigos de creación de casa, perfiles, selector de casa, panel de admin, **tests de aislamiento** | `backend-dev` Opus (reglas y auth son el punto de riesgo) · `frontend-dev` Sonnet · `security-reviewer` Opus |
| **M2 Shell** | E2 | Panel con widgets, activar módulos por casa, actividad, PWA instalable | backend Opus · frontend Sonnet |
| **M3 Primer uso real** | E4 (+ E3) | Lista de la compra offline y en tiempo real, desplegada con Tailscale y backups | offline/outbox: Opus · resto: Sonnet · deploy: Sonnet + revisión Opus |
| **M4 Más módulos** | E5, E6 | Tareas con rotación · registro e informe de gastos de la casa | lógica de recurrencia y del informe: Opus · UI: Sonnet |
| **M5 Avisos** | E8 | Push web con preferencias | Opus (VAPID, seguridad) · UI: Sonnet |
| **M6 Cocina** | E7 | Recetas, import JSON-LD vía `safehttp`, menú → compra | backend Opus · UI Sonnet |
| **M7 Nativo** | E9 | APK Android con push FCM y deep links | Sonnet con revisión Opus |

**Criterio de modelo:** Sonnet 5.5 para lo acotado y mecánico (docs, plantillas, UI sobre una API ya definida, tests locales, configuración). Opus 5.5 para auth, API rules, sincronización offline, cálculo de dinero/recurrencias, seguridad y revisiones.

## 12. Decisiones abiertas y recomendación

| # | Decisión | Recomendación | Bloquea |
|---|---|---|---|
| 1 | Nombre e icono | Provisional "Hub Familiar" | Manifest de la PWA (E2), no antes |
| 2 | Hosting | **Decidido (29/11/2026):** Oracle Cloud "Always Free" (VM ARM) + Tailscale Funnel, sin dominio; plan B VPS de ~4–5 €/mes con el mismo compose. Pendiente antes de publicar en Oracle: nombre de la dirección y si se pasa la cuenta a "Pay As You Go" | E3 |
| 7 | Backups y avisos | **Decidido (29/11/2026):** Backblaze B2, copia diaria de madrugada, 14 copias; UptimeRobot + Healthchecks.io; actualización nocturna tras la copia, solo de versiones publicadas | E3 |
| 8 | Panel técnico `/_/` | **Decidido (29/11/2026):** no accesible desde la URL pública, solo red privada Tailscale o consola (§10) | E3 |
| 3 | Apple / Google Play | PWA + APK directo; pagar solo si hace falta | E9 |
| 4 | SMTP | **Decidido:** SMTP desde M1 (login OTP). Brevo gratis; dominio propio solo si los correos caen en spam | E1 (configurar antes de probar con la familia) |
| 5 | Login con Google | Posponer; solo vincular cuentas existentes | Nada |
| 6 | Multi-idioma | Solo español, textos centralizados | Nada |
