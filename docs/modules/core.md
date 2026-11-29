# Núcleo (core)

El núcleo no es un módulo enchufable: siempre está activo y da identidad, casas, miembros y administración a todos los módulos. Código en `server/internal/core/` y `web/src/core/`. El diseño completo está en [ARCHITECTURE.md §3 y §4](../ARCHITECTURE.md#3-usuarios-login-y-alta); aquí solo se resume lo que hace falta para operar y extender el núcleo.

## Qué incluye

- **Login sin contraseña**: email + código de 6 dígitos por correo (OTP de PocketBase), con topes por usuario además del rate limit por IP ([§3.1](../ARCHITECTURE.md#31-cuentas-y-sesión)).
- **Límite de peticiones de `/api/hub/*`**: 30 por minuto. Con sesión, el límite es **por persona** (una familia en la misma wifi no lo comparte), también para la sesión de superusuario; las rutas anónimas (`/api/hub/join`, `/api/hub/access`, y cualquier petición sin sesión) siguen limitadas **por IP**, también si se llaman con sesión. El código OTP mantiene sus propios límites por IP.
- **Límite de peticiones de `/api/m/*`** (rutas propias de los módulos): 120 por minuto **por persona** con sesión, aparte del de `/api/hub/*`. Sin sesión se aplica el límite por IP de PocketBase.
- **Camino A**: el admin de plataforma (o el owner) añade miembros por email; reciben un correo de bienvenida ([§3.3](../ARCHITECTURE.md#33-camino-a--el-admin-u-owner-añade-miembros-por-email)).
- **Camino B**: el admin genera un código de un solo uso (`/join#<código>`) con el que alguien crea su propia casa y queda como owner ([§3.4](../ARCHITECTURE.md#34-camino-b--código-de-creación-de-casa)).
- **Enlace de acceso de emergencia** para cuando el correo no llega ([§3.5](../ARCHITECTURE.md#35-enlace-de-acceso-de-emergencia-si-el-correo-no-llega)); ver más abajo cómo usarlo.
- **Perfiles por casa**, **selector de casa**, **ajustes de la casa** y **panel `/admin`** (casas, usuarios, códigos y enlaces de acceso).

## Decisión sobre las reglas de acceso

Todo el aislamiento entre casas se apoya en la colección `memberships` (una fila por usuario y casa, con su rol). Las API rules **no se escriben a mano**: las genera `server/internal/core/rules` (`rules.Member("household")`, `rules.HouseholdOwner("household")`), y cada colección nueva demuestra su aislamiento con `coretest.AssertIsolation`.

En la fase 1 de E1 se decidió **usar alias de `@collection` y descartar el plan B** (un campo `members` en `households` mantenido por hooks): con PocketBase v0.40.6, un mismo alias se resuelve como un único JOIN, de modo que «esta casa» y «este usuario» se comprueban en la **misma fila** de `memberships`. La evidencia (test `TestMemberRuleIsolation` con el caso trampa) y el detalle están en [ARCHITECTURE.md §4](../ARCHITECTURE.md#4-aislamiento-entre-casas-lo-más-crítico). Si se actualiza PocketBase, ese test es el que confirma que la decisión sigue siendo válida.

Las altas, bajas y cambios de rol nunca pasan por las reglas genéricas: van por rutas `/api/hub/...` con la lógica en servicios Go ([§3.7](../ARCHITECTURE.md#37-roles-y-permisos)).

## Variables de entorno

Se leen del entorno del proceso (en desarrollo, `npm run dev` carga `.env`; en Docker, `env_file`). Plantilla: [`.env.example`](../../.env.example). Los valores SMTP y de copias nunca se guardan en la base de datos: se aplican en memoria al arrancar y se quitan de cualquier guardado de ajustes (panel o migraciones). Un valor no válido impide arrancar con un mensaje en español que nombra la variable, nunca su valor. Producción: [`deploy/README.md`](../../deploy/README.md). La dirección de escucha no es una variable: se pasa con `serve --http=…` (el `Dockerfile` usa `0.0.0.0:8090` y `npm run dev`, `127.0.0.1:8090`).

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
| `HUB_TRUSTED_PROXY_HEADER` | En producción | vacío (no se confía en ninguna cabecera) | Cabecera cuya IP **más a la derecha** es la del cliente (la que añade el proxy). `deploy/compose.yaml` fija `X-Forwarded-For` (Tailscale). Vacío en desarrollo: con ella puesta y sin proxy delante, cualquiera podría elegir su IP. |
| `HUB_BACKUP_CRON` | No | vacío (sin copias automáticas); `compose.yaml` usa `30 1 * * *` | Cron de la copia automática, en UTC (01:30 UTC = 02:30/03:30 en Madrid). |
| `HUB_BACKUP_MAX_KEEP` | No | `14` | Copias automáticas que se conservan (1–1000). |
| `S3_ENDPOINT`, `S3_BUCKET`, `S3_REGION`, `S3_ACCESS_KEY`, `S3_SECRET` | Todas o ninguna | vacías (copias solo en `pb_data/backups`) | Bucket S3 de las copias (Backblaze B2). Solo en memoria. `S3_ENDPOINT` debe ser `https://`. Si falta alguna o es inválida, el servidor no arranca y dice cuál. `S3_REGION` sola (la plantilla trae `auto`) no activa S3. |
| `S3_FORCE_PATH_STYLE` | No | `false` | `true` si el proveedor exige rutas `endpoint/bucket`. |
| `HUB_BACKUP_PING_URL` | No | vacío | URL `https://` de latido de Healthchecks.io tras cada copia correcta (`<url>/fail` si falla), por `safehttp`. Si el latido falla se registra en el log sin la URL; la copia sigue siendo válida. |
| `HUB_IMAGE_TAG`, `TS_HOSTNAME`, `TS_AUTHKEY` | Solo `compose.yaml` | `stable`, `hub`, vacío | Versión de la imagen, nombre de la máquina en el tailnet (parte de la URL) y clave de Tailscale del primer arranque. El servidor no las lee. `TS_AUTHKEY` va en `tailscale.env` (plantilla `deploy/tailscale.env.example`), que solo lee el contenedor `tailscale`. |
| `VAPID_*` | — | — | Reservadas para push (E8); el núcleo aún no las usa. |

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

Cubren los flujos críticos del núcleo en `web/e2e/core.spec.ts` (camino A, camino B, aislamiento en la UI, cierre de sesión, módulos y PWA) y los de la lista de la compra en `web/e2e/shopping.spec.ts` (sin conexión, tiempo real, conflicto e higiene; ver [`shopping.md`](shopping.md#pruebas)). No forman parte de `npm run validate`.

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

Los datos se siembran con la propia app, nunca tocando la base de datos: en `core.spec.ts` el admin entra con su código desde Mailpit y crea casas y códigos en `/admin`; en `shopping.spec.ts` se usa la misma API pública que la web (`web/e2e/support/seed.ts`: entrar por código, crear casas, añadir miembros, activar módulos). Los códigos y tokens solo se leen en memoria, nunca se imprimen. Las pruebas van en serie y cada persona entra una sola vez, porque el servidor limita los códigos por IP; por eso no hay reintentos de Playwright. Como `shopping.spec.ts` corre después de `core.spec.ts` y comparte ese límite (5 entradas cada 180 s), su siembra espera a que se libere la ventana cuando el servidor responde 429 (puede tardar hasta unos 3 minutos). La configuración está en `web/playwright.config.ts` y el arranque de servidores en `web/e2e/launch.mjs`.

En GitHub Actions corre como workflow `E2E` (`.github/workflows/e2e.yml`) en cada PR y en `main`, en Ubuntu. No es un check obligatorio; si falla, el informe HTML se sube como artefacto `playwright-report` (3 días).

Si falla por «no se pudo borrar … home-hub-e2e», queda un servidor e2e anterior en marcha: ciérralo y repite.

## Instalar la app (PWA)

La web se instala como una app en el móvil, sin tienda.

- **Android (Chrome):** abre la dirección del Hub y pulsa el botón **Instalar** o el menú ⋮ → **Instalar aplicación**.
- **iPhone (Safari):** abre la dirección en Safari, pulsa **Compartir** → **Añadir a pantalla de inicio**.
- **Actualizaciones:** cuando hay una versión nueva, la app muestra «Hay una versión nueva»; pulsa **Actualizar**. Para que el móvil la detecte pronto, el servidor envía `sw.js`, `index.html`, `manifest.webmanifest` y el resto de ficheros sin hash (también la navegación que cae en `index.html`) con `Cache-Control: no-cache`; solo los ficheros con hash de `assets/` llevan caché larga (`max-age=31536000, immutable`).
- **Sin conexión:** la app se abre (el armazón de pantallas queda en caché), pero los datos necesitan conexión.
