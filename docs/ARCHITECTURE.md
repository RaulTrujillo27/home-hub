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

## 3. Usuarios, login e invitaciones

### 3.1 Cuentas
- Colección auth `users` de PocketBase con **`createRule = null`**: el endpoint estándar de registro está cerrado. Login con **email + contraseña** (`authWithPassword`).
- `platform_role` (`admin | user`) en `users` distingue al admin de plataforma. Los *superusers* de PocketBase quedan solo para operar (panel `/_/`, restaurar), no para la app.
- El primer admin se crea en el arranque si no existe, con `HUB_ADMIN_EMAIL`/`HUB_ADMIN_PASSWORD` desde `.env`.

### 3.2 Alta: `POST /api/hub/join`
Única forma de crear una cuenta.
```
body: { code, email, password, passwordConfirm, name }
1. Normaliza el código → sha256 → busca en platform_invites o household_invites por hash.
2. Comprueba: no revocado, no caducado, uses < max_uses.      (si falla → 400 genérico "Código no válido")
3. En UNA transacción: crea el user · uses++ · si es invitación de casa → crea membership(role del token).
4. Responde como un login (token + record), así la app entra directamente.
```
- Tokens: 32 bytes aleatorios (`crypto/rand`) en base64url. Solo se guarda el **hash**; el valor en claro se muestra una vez (enlace + QR).
- **Rate limit** de PocketBase activado para `/api/hub/*` y el login, para frenar fuerza bruta.
- Mensajes de error genéricos: no se revela si un email existe ni por qué falla un código.
- Usuario que ya tiene cuenta: abre el enlace → login → `POST /api/hub/invites/accept {token}` (autenticado) → membership.

### 3.3 Sesión
- El SDK JS guarda el JWT en su `authStore` (localStorage en la PWA; en Capacitor también funciona, con la opción de pasarlo a `@capacitor/preferences`). `authRefresh` al abrir la app.
- **Logout** = `authStore.clear()` + `queryClient.clear()` + borrar la base Dexie + limpiar caches del SW con datos de usuario (requisito de `security-reviewer`).

### 3.4 Recuperar contraseña
- Con SMTP (Brevo/Resend, plan gratis): flujo nativo `requestPasswordReset`.
- Sin SMTP: el admin de plataforma pulsa "Generar enlace de reseteo" → ruta `/api/hub/admin/reset-link/{userId}` usa el token de reseteo nativo de PocketBase (un solo uso, caduca) y se lo pasa al usuario por WhatsApp.

### 3.5 Login con Google (decisión abierta §11.5)
PocketBase trae OAuth2. Recomendación: **posponer**. Si se activa, solo para **vincular** a una cuenta existente: un hook en el auth OAuth2 rechaza la creación de usuarios nuevos, para que el registro siga cerrado.

### 3.6 Roles y permisos
| Acción | Regla |
|---|---|
| Leer datos de la casa / usar módulos | membership de la casa |
| Invitar, expulsar, activar módulos, editar casa | membership con `role ∈ {owner, admin}` |
| Cambiar roles | owner/admin, **nunca a sí mismo hacia arriba**; nadie degrada ni expulsa al owner |
| Transferir propiedad / borrar casa / exportar | solo owner (ruta propia en transacción) |

Los cambios de `role` en `memberships` **no** se hacen con `updateRule` genérica: van por rutas `/api/hub/households/{id}/members/...` con la lógica en un servicio Go testeado.

## 4. Aislamiento entre casas (lo más crítico)

- Todas las colecciones de módulo tienen `household` (relación obligatoria, `cascadeDelete`).
- Las reglas **no se escriben a mano**: un helper Go las genera y lo usan todos los módulos:
  ```go
  // internal/core/rules
  rules.Member("household")          // list/view/create/update/delete para miembros
  rules.HouseholdAdmin("household")  // solo owner/admin
  ```
  Implementación inicial (alias para forzar **una sola fila** de memberships):
  `@request.auth.id != "" && @collection.memberships:m.household ?= household && @collection.memberships:m.user ?= @request.auth.id`
- Además, en create/update: `@request.body.household` también debe ser una casa del usuario (no puede "mover" un registro a otra casa).
- **Test de matriz obligatorio** para cada colección (helper compartido `coretest.AssertIsolation`): con dos casas A y B y un usuario de B, comprobar que no puede **list / view / create / update / delete** en A, ni mover un registro de B a A. Incluye el caso trampa: un usuario que es miembro de A *y* de otra casa C no debe poder leer B (esto detecta si las dos condiciones se evalúan en filas distintas).
- Si el alias no garantiza la misma fila en la versión de PocketBase fijada, plan B: campo `members` (relación múltiple) en `households`, mantenido por hooks de `memberships`, con regla `household.members.id ?= @request.auth.id`. Se decide en E1 con el test delante.

## 5. Módulos enchufables

- **Backend:** cada módulo implementa `Module { ID(); Dependencies(); Register(app) }`. `cmd/hub/main.go` tiene la lista; el registro comprueba dependencias y ciclos al arrancar. Las rutas cuelgan de `/api/m/<id>/` con un middleware que exige membership **y** el módulo activo en `household_modules`.
- **Comunicación entre módulos:** solo mediante interfaces públicas (`shopping.Service`). Ningún import de paquetes internos de otro módulo.
- **Frontend:** `web/src/modules/index.ts` lista los manifiestos `HubModule`. El shell monta sus rutas bajo `/h/:householdId/<id>`, pinta el menú según los módulos activos de la casa y compone el panel con sus `Widget`.
- **Actividad:** el core expone `activity.Record(app, household, actor, module, action, ref, summary)`; los módulos lo llaman desde sus servicios.

## 6. Frontend

```
web/src/
  core/        auth (login, join/:token, reset), selector de casa, shell/nav, panel, ajustes de casa, perfiles
  modules/     <id>/module.ts · routes · components · api.ts (queries con householdId en la key) · *.test.tsx
  ui/          Button, Sheet, ListItem, EmptyState, ErrorState, Skeleton, Avatar(color), …
  lib/         pb.ts (cliente único), queryClient, i18n (textos en es, centralizados por módulo)
```
- Rutas públicas: `/login`, `/join/:token`, `/reset/:token`. Todo lo demás exige sesión.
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
| 2. **Android con Capacitor** | `mobile/` envuelve `web/dist`. El SDK apunta a `HUB_PUBLIC_URL`. Deep links (App Links) para `https://<host>/join/<token>`. Push por FCM. APK firmado distribuido a mano | 0 € (Play Store: pago único opcional) | E9, cuando la lista de la compra esté estable |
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

Orden según dependencias (épicas de `BOOTSTRAP.md`). Cada épica se divide en fases de ≤ 500 líneas, una PR por fase.

| Hito | Épicas | Resultado visible | Agentes y modelo |
|---|---|---|---|
| **M0 Bootstrap** | — | Repo, workflow, esqueleto que compila, CI verde, backlog en GitHub | Tooling: Sonnet · esqueleto web: Sonnet · esqueleto Go + `safehttp`: Opus |
| **M1 Identidad** | E1 | Alta con código, crear casa, invitar por enlace/QR, perfiles, selector de casa, roles, **tests de aislamiento** | `backend-dev` Opus (reglas y auth son el punto de riesgo) · `frontend-dev` Sonnet · `security-reviewer` Opus |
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
| 4 | SMTP | Empezar sin SMTP (enlaces del admin); añadir Brevo si molesta | Nada (E1 soporta ambos) |
| 5 | Login con Google | Posponer; solo vincular cuentas existentes | Nada |
| 6 | Multi-idioma | Solo español, textos centralizados | Nada |
