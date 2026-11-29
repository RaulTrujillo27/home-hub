# Núcleo (core)

El núcleo no es un módulo enchufable: siempre está activo y da identidad, casas, miembros y administración a todos los módulos. Código en `server/internal/core/` y `web/src/core/`. El diseño completo está en [ARCHITECTURE.md §3 y §4](../ARCHITECTURE.md#3-usuarios-login-y-alta); aquí solo se resume lo que hace falta para operar y extender el núcleo.

## Qué incluye

- **Login sin contraseña**: email + código de 6 dígitos por correo (OTP de PocketBase), con topes por usuario además del rate limit por IP ([§3.1](../ARCHITECTURE.md#31-cuentas-y-sesión)).
- **Límite de peticiones de `/api/hub/*`**: 30 por minuto. Con sesión, el límite es **por persona** (una familia en la misma wifi no lo comparte); las rutas anónimas (`/api/hub/join`, `/api/hub/access`, y cualquier petición sin sesión) siguen limitadas **por IP**, también si se llaman con sesión. El código OTP mantiene sus propios límites por IP.
- **Camino A**: el admin de plataforma (o el owner) añade miembros por email; reciben un correo de bienvenida ([§3.3](../ARCHITECTURE.md#33-camino-a--el-admin-u-owner-añade-miembros-por-email)).
- **Camino B**: el admin genera un código de un solo uso (`/join#<código>`) con el que alguien crea su propia casa y queda como owner ([§3.4](../ARCHITECTURE.md#34-camino-b--código-de-creación-de-casa)).
- **Enlace de acceso de emergencia** para cuando el correo no llega ([§3.5](../ARCHITECTURE.md#35-enlace-de-acceso-de-emergencia-si-el-correo-no-llega)); ver más abajo cómo usarlo.
- **Perfiles por casa**, **selector de casa**, **ajustes de la casa** y **panel `/admin`** (casas, usuarios, códigos y enlaces de acceso).

## Decisión sobre las reglas de acceso

Todo el aislamiento entre casas se apoya en la colección `memberships` (una fila por usuario y casa, con su rol). Las API rules **no se escriben a mano**: las genera `server/internal/core/rules` (`rules.Member("household")`, `rules.HouseholdOwner("household")`), y cada colección nueva demuestra su aislamiento con `coretest.AssertIsolation`.

En la fase 1 de E1 se decidió **usar alias de `@collection` y descartar el plan B** (un campo `members` en `households` mantenido por hooks): con PocketBase v0.40.6, un mismo alias se resuelve como un único JOIN, de modo que «esta casa» y «este usuario» se comprueban en la **misma fila** de `memberships`. La evidencia (test `TestMemberRuleIsolation` con el caso trampa) y el detalle están en [ARCHITECTURE.md §4](../ARCHITECTURE.md#4-aislamiento-entre-casas-lo-más-crítico). Si se actualiza PocketBase, ese test es el que confirma que la decisión sigue siendo válida.

Las altas, bajas y cambios de rol nunca pasan por las reglas genéricas: van por rutas `/api/hub/...` con la lógica en servicios Go ([§3.7](../ARCHITECTURE.md#37-roles-y-permisos)).

## Variables de entorno

Se leen del entorno del proceso (en desarrollo, `npm run dev` carga `.env`; en Docker, `env_file`). Plantilla: [`.env.example`](../../.env.example). Los valores SMTP nunca se guardan en la base de datos.

| Variable | Obligatoria | Por defecto | Para qué sirve |
|---|---|---|---|
| `HUB_PUBLIC_URL` | Recomendada | URL de la app en los ajustes de PocketBase | URL pública de la web. Base de los enlaces de bienvenida, `/join#…` y `/access#…` (también los que imprime `hub access-link`). |
| `HUB_ADMIN_EMAIL` | Sí, al crear la instancia | vacío (no crea admin) | Email del primer admin de plataforma. En cada arranque se crea o se promueve a admin si hace falta; nunca degrada a nadie. |
| `HUB_ADMIN_NAME` | No | vacío | Nombre visible del admin cuando se crea su cuenta. |
| `SMTP_HOST` | Sí | vacío (sin correo) | Servidor SMTP. Vacío desactiva el correo y, con él, el login. En local: `localhost` con Mailpit. |
| `SMTP_PORT` | No | `587` | Puerto SMTP (1–65535). Mailpit: `1025`. Producción: `465` con `SMTP_TLS=true`. |
| `SMTP_USER` | Según proveedor | vacío | Usuario SMTP. |
| `SMTP_PASSWORD` | Según proveedor | vacío | Contraseña SMTP. Solo en memoria. |
| `SMTP_SENDER` | Sí, si hay `SMTP_HOST` | — | Remitente, `Nombre <email>` o solo el email. Si no es válido, el servidor no arranca. |
| `SMTP_TLS` | No | vacío (`false`) | `true` = TLS implícito (puerto 465). Vacío: STARTTLS solo si el servidor lo ofrece; solo aceptable en local. |
| `HUB_HTTP_ADDR` | — | — | Hoy **no la lee** el servidor: la dirección se pasa con `serve --http=…` (el `Dockerfile` usa `0.0.0.0:8090` y `npm run dev`, `127.0.0.1:8090`). |
| `VAPID_*`, `S3_*` | — | — | Reservadas para push (E8) y backups (E3); el núcleo aún no las usa. |

## Enlace de acceso de emergencia

Para cuando a alguien no le llega el código (correo caído, spam, bloqueo temporal por demasiados intentos). El enlace entra en la cuenta sin código, **sirve una sola vez y caduca en 24 h**; crear otro anula el anterior que no se haya usado. Envíalo solo a esa persona y por un canal privado.

**Desde la web (admin de plataforma):** `/admin` → pestaña **Usuarios** → **Crear enlace de acceso** en la persona. El enlace (`<HUB_PUBLIC_URL>/access#…`) se muestra **una sola vez**: cópialo y compártelo; al ocultarlo o salir de la página ya no se puede recuperar (crea otro si hace falta).

**Desde la consola del servidor** (por ejemplo, el propio admin sin correo): el binario imprime el enlace solo en la salida estándar, nunca en los logs.

```sh
# Docker (imagen de deploy/): la variable HUB_PUBLIC_URL llega por env_file
docker compose -f deploy/compose.yaml exec hub /app/hub access-link persona@ejemplo.com

# Binario local (desde server/), con la misma carpeta de datos que el servidor
go run ./cmd/hub access-link persona@ejemplo.com --dir=./pb_data
```

La persona abre el enlace, la página `/access` lo canjea y entra. Si ya se usó o caducó, verá «Enlace no válido o caducado».

## Tests e2e (Playwright)

Cubren los flujos críticos del núcleo en `web/e2e/core.spec.ts`: camino A, camino B, aislamiento en la UI (un miembro no ve otra casa ni entrando por URL) y cierre de sesión. No forman parte de `npm run validate`.

**Requisitos:** Go y Node (no hace falta Docker) y el navegador de Playwright la primera vez:

```sh
cd web && npx playwright install chromium
```

**Ejecutar** desde la raíz del repo:

```sh
npm run e2e
```

Playwright levanta solo una pila desechable en puertos propios (no choca con `npm run dev` ni `npm run mail`) y la para al terminar:

| Servicio | Dirección | Qué es |
|---|---|---|
| Mailpit | SMTP `127.0.0.1:11025`, API `127.0.0.1:18025` | Captura los correos; los tests leen de su API los códigos y enlaces. |
| Servidor Go | `127.0.0.1:18090` | Se compila y arranca con una carpeta de datos nueva en el temporal del sistema (`home-hub-e2e`, se borra en cada ejecución) y `HUB_ADMIN_EMAIL=admin@example.test`. |
| Web (`vite build` + `vite preview`) | `http://localhost:5174` | La web compilada con su service worker, con `/api` redirigido al servidor anterior (`HUB_API_URL`). |

Los datos se siembran con la propia app (el admin entra con su código desde Mailpit y crea casas y códigos en `/admin`), nunca tocando la base de datos. Las pruebas van en serie y cada persona entra una sola vez, porque el servidor limita los códigos por IP; por eso no hay reintentos. La configuración está en `web/playwright.config.ts` y el arranque de servidores en `web/e2e/launch.mjs`.

Si falla por «no se pudo borrar … home-hub-e2e», queda un servidor e2e anterior en marcha: ciérralo y repite.

## Instalar la app (PWA)

La web se instala como una app en el móvil, sin tienda.

- **Android (Chrome):** abre la dirección del Hub y pulsa el botón **Instalar** o el menú ⋮ → **Instalar aplicación**.
- **iPhone (Safari):** abre la dirección en Safari, pulsa **Compartir** → **Añadir a pantalla de inicio**.
- **Actualizaciones:** cuando hay una versión nueva, la app muestra «Hay una versión nueva»; pulsa **Actualizar**. Para que el móvil la detecte pronto, el servidor envía `sw.js`, `index.html`, `manifest.webmanifest` y el resto de ficheros sin hash (también la navegación que cae en `index.html`) con `Cache-Control: no-cache`; solo los ficheros con hash de `assets/` llevan caché larga (`max-age=31536000, immutable`).
- **Sin conexión:** la app se abre (el armazón de pantallas queda en caché), pero los datos necesitan conexión.
