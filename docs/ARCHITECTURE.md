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
- Colección auth `users` con **`createRule = null`** (registro estándar cerrado), **auth por contraseña desactivada** y **OTP activado** (código de 6 dígitos, caduca a los 10 min). El campo de contraseña interno de PocketBase se rellena con un valor aleatorio que nadie conoce.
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
- **Estado por casa:** colección `household_modules` (`household`, `module_id`, `enabled`, `settings` json; único `household+module_id`). La leen los miembros (`rules.Member`); solo escribe el backend. Una fila con un `module_id` que ya no está en el binario se ignora.
  - `GET /api/hub/households/{id}/modules` (miembros y admin de plataforma) → `{ "items": [{ "id", "dependencies", "enabled", "settings" }] }` con los módulos registrados en orden de dependencias.
  - `PUT /api/hub/households/{id}/modules/{moduleId}` con `{ "enabled": bool }` (owner o admin; idempotente; `moduleId` desconocido → 404) responde la misma lista. En una transacción: al activar, activa también sus dependencias inactivas (D1); al desactivar, se rechaza con 400 si algún módulo activo depende de él, nombrándolos (D2). Cada cambio deja un evento núcleo en la actividad.
- **Rutas de módulo:** solo con `modules.Routes(se, id)`, que devuelve el grupo `/api/m/<id>/households/{householdId}`: sin sesión → 401; sin membership (también admin de plataforma y casa inexistente, mismo mensaje) → 403; módulo desactivado en esa casa → 403.
- **Reglas de colección:** `rules.ModuleMember("household", "<id>")` = `rules.Member` + fila activa de `household_modules` para esa casa y módulo (mismo alias, misma fila; también para la casa destino de un cambio de `household`). Con el módulo desactivado, sus datos no se pueden leer ni cambiar ni por la API genérica `/api/collections/...`, pero **no se borran** y vuelven al reactivarlo (D3). `rules.OwnerOf("household")` es un fragmento para combinar ("owner de la casa").
- **Comunicación entre módulos:** solo mediante interfaces públicas (`shopping.Service`). Ningún import de paquetes internos de otro módulo.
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

- Lectura siempre desde Dexie; TanStack Query refleja Dexie.
- Escrituras → **outbox** en Dexie con **IDs generados en cliente** (formato de id de PocketBase, 15 caracteres) → operaciones idempotentes (crear dos veces el mismo id = no-op).
- Al recuperar la red: se vacía el outbox en orden; conflictos "último en escribir gana por campo" y "marcado gana sobre desmarcado".
- Con conexión: suscripción realtime a `shopping_items` filtrada por lista → actualiza Dexie.
- Indicador "pendiente de sincronizar" por ítem y global.

## 8. Notificaciones push

1. **Web Push (E8):** claves VAPID en `.env`, `push_subscriptions` por usuario y dispositivo, preferencias por módulo. Envío desde Go; las suscripciones caducadas (410) se borran. En iOS funciona solo con la PWA instalada (iOS ≥ 16.4).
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

- `deploy/Dockerfile` multi-stage: `node` (build web) → `golang` (build con `web/dist` embebido, `CGO_ENABLED=0`) → `distroless`/`alpine`. Un volumen `pb_data`.
- `deploy/compose.yaml`: servicio `hub` + sidecar `tailscale` con Funnel → HTTPS público en `*.ts.net`.
- Backups: backup S3 nativo de PocketBase programado (cron diario, retención N) a R2 o B2. `deploy/RESTORE.md` con un ensayo de restauración real.
- Migrar a Oracle Cloud Free (opción C) = mismo `compose.yaml` en otra máquina + restaurar backup.

## 11. Plan de construcción

Orden según dependencias (épicas de `BOOTSTRAP.md`). Cada épica se divide en fases; una PR puede juntar varias fases relacionadas, sin límite de líneas (decisión del propietario, 28/11/2026).

| Hito | Épicas | Resultado visible | Agentes y modelo |
|---|---|---|---|
| **M0 Bootstrap** | — | Repo, workflow, esqueleto que compila, CI verde, backlog en GitHub | Tooling: Sonnet · esqueleto web: Sonnet · esqueleto Go + `safehttp`: Opus |
| **M1 Identidad** | E1 | Login con código por email, el admin crea casas y añade miembros por email, códigos de creación de casa, perfiles, selector de casa, panel de admin, **tests de aislamiento** | `backend-dev` Opus (reglas y auth son el punto de riesgo) · `frontend-dev` Sonnet · `security-reviewer` Opus |
| **M2 Shell** | E2 | Panel con widgets, activar módulos por casa, actividad, PWA instalable | backend Opus · frontend Sonnet |
| **M3 Primer uso real** | E4 (+ E3) | Lista de la compra offline y en tiempo real, desplegada con Tailscale y backups | offline/outbox: Opus · resto: Sonnet · deploy: Sonnet + revisión Opus |
| **M4 Más módulos** | E5, E6 | Tareas con rotación · gastos con simplificación de deudas | lógica de recurrencia y reparto: Opus · UI: Sonnet |
| **M5 Avisos** | E8 | Push web con preferencias | Opus (VAPID, seguridad) · UI: Sonnet |
| **M6 Cocina** | E7 | Recetas, import JSON-LD vía `safehttp`, menú → compra | backend Opus · UI Sonnet |
| **M7 Nativo** | E9 | APK Android con push FCM y deep links | Sonnet con revisión Opus |

**Criterio de modelo:** Sonnet 5.5 para lo acotado y mecánico (docs, plantillas, UI sobre una API ya definida, tests locales, configuración). Opus 5.5 para auth, API rules, sincronización offline, cálculo de dinero/recurrencias, seguridad y revisiones.

## 12. Decisiones abiertas y recomendación

| # | Decisión | Recomendación | Bloquea |
|---|---|---|---|
| 1 | Nombre e icono | Provisional "Hub Familiar" | Manifest de la PWA (E2), no antes |
| 2 | Hosting | A (casa + Tailscale Funnel); migrar a C si hace falta | E3 |
| 3 | Apple / Google Play | PWA + APK directo; pagar solo si hace falta | E9 |
| 4 | SMTP | **Decidido:** SMTP desde M1 (login OTP). Brevo gratis; dominio propio solo si los correos caen en spam | E1 (configurar antes de probar con la familia) |
| 5 | Login con Google | Posponer; solo vincular cuentas existentes | Nada |
| 6 | Multi-idioma | Solo español, textos centralizados | Nada |
