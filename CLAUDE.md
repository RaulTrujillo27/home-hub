# Hub Familiar — guía para Claude Code

Este fichero se carga en cada sesión. La documentación de referencia está en `docs/`; léela solo cuando sea relevante.

| Fichero | Cuándo leerlo |
|---|---|
| `docs/PRODUCT.md` | Visión, dominio, módulos, hosting y roadmap |
| `docs/ARCHITECTURE.md` | Diseño técnico (auth, invitaciones, aislamiento, offline, push, móvil, despliegue) y plan por hitos |
| `docs/WORKFLOW.md` | Issues, agentes y comandos. **Obligatorio antes de trabajar en una issue** |
| `docs/modules/core.md` | Núcleo: decisión de reglas, variables de entorno, enlace de acceso de emergencia, e2e |
| `docs/modules/README.md` | Cómo crear un módulo (guía, checklist y tests obligatorios) |
| `docs/BOOTSTRAP.md` | Solo al inicializar el repositorio |

**Sin `server/` ni `web/`: estás en bootstrap; lee `docs/BOOTSTRAP.md` y no implementes producto todavía.**

## Qué es

Plataforma familiar privada, **solo por invitación**, donde cada grupo (una pareja, unos padres, unos amigos) tiene **su casa** (la crea el admin de plataforma y añade a sus miembros por email, o alguien la crea con un código que le da el admin), cada miembro dice **quién es** (perfil por casa) y la casa activa **apps/módulos** (lista de la compra, tareas, gastos compartidos, menú y recetas…). Un usuario puede pertenecer a varias casas. Grupo de usuarios pequeño (decenas, no miles). Coste de infraestructura objetivo: **0 €**.

Se usa como **PWA instalable** (offline en la lista de la compra, notificaciones push) y más adelante como **app nativa** empaquetada con Capacitor a partir del mismo código web.

## Stack (decidido — no cambiar sin issue `type:tech-debt` aprobada)

- **Backend:** Go + **PocketBase usado como framework** (`github.com/pocketbase/pocketbase`), SQLite. Migraciones en Go, rutas y hooks en Go. Un único binario que además sirve la web compilada (`embed.FS`).
- **Frontend:** React + TypeScript + Vite, TanStack Router + TanStack Query, Tailwind CSS, `vite-plugin-pwa`, SDK oficial `pocketbase` (JS). Dexie (IndexedDB) para el offline de la lista de la compra.
- **Tests:** `go test` (con `tests.ApiScenario` de PocketBase) · Vitest + Testing Library · Playwright para e2e de flujos críticos.
- **Nativo (fase posterior):** Capacitor en `mobile/`, envolviendo el build de `web/`.
- **Despliegue:** una imagen Docker (`deploy/`), portable a mini-PC en casa o VM gratuita. Copias con el backup S3 nativo de PocketBase.
- **Idioma:** UI y documentación en **español**; código, identificadores, commits y nombres de ramas en inglés.

## Estructura del monorepo

```
server/                    ← Go
  cmd/hub/main.go          ← arranque: registra core + módulos
  internal/core/           ← auth, invitaciones, casas, miembros, módulos activos, push, actividad
  internal/modules/<id>/   ← un módulo = migraciones + rutas + hooks + tests propios
  internal/platform/       ← utilidades compartidas (ssrf-safe http client, money, recurrence…)
web/                       ← React PWA
  src/core/                ← shell, auth, selector de casa, perfiles, panel, registro de módulos
  src/modules/<id>/        ← un módulo = module.ts (manifiesto) + rutas + componentes + api + tests
  src/ui/                  ← componentes de diseño compartidos
mobile/                    ← Capacitor (cuando toque)
deploy/                    ← Dockerfile, compose, scripts de backup/restore
docs/                      ← PRODUCT, WORKFLOW, BOOTSTRAP, docs/modules/<id>.md
.claude/                   ← agents/, commands/, context/
.github/                   ← ISSUE_TEMPLATE/, workflows/, pull_request_template.md
```

## Reglas de oro

1. **Todo funciona por issues.** No se implementa nada sin una issue `ready` (gate humano). Los agentes **nunca hacen merge**. Ver `WORKFLOW.md`.
2. **Aislamiento entre casas (multi-tenant) es sagrado.** Toda colección de datos de un módulo lleva `household` (relación obligatoria) y sus API rules exigen que `@request.auth.id` sea miembro de esa casa. **Cada colección nueva incluye un test que demuestra que un usuario de otra casa no puede listar, ver, crear, editar ni borrar.** Sin ese test, la PR no se abre.
3. **Registro cerrado y sin contraseñas.** La colección `users` tiene `createRule = null` y solo login por código de email (OTP). Las cuentas solo las crea el backend: al añadir un email a una casa (admin de plataforma u owner) o al canjear un código de creación de casa en `/api/hub/join`. Nunca abrir el registro. Detalle en `ARCHITECTURE.md` §3.
4. **Un módulo es enchufable.** Se registra en un único punto (backend `cmd/hub/main.go`, frontend `web/src/modules/index.ts`), declara su manifiesto (`id`, nombre, icono, rutas, widget del panel, dependencias) y cada casa decide si lo activa. **Ningún módulo importa código interno de otro**: si `meals` necesita añadir a la compra, usa la interfaz pública que `shopping` expone (`shopping.Service`) y lo declara como dependencia.
5. **Dinero en céntimos enteros** (`int64`), nunca float. Reparto con regla de resto determinista y documentada.
6. **Fechas en UTC** en base de datos; la casa tiene `timezone` y la UI convierte.
7. **Peticiones a URLs externas solo desde el backend** y siempre con el cliente `internal/platform/safehttp` (solo http/https, bloquea IPs privadas/loopback/link-local también tras redirecciones, timeout, límite de tamaño). Nunca desde el navegador.
8. **Secretos solo en variables de entorno** (`.env`, no versionado; `.env.example` sí). Nunca en el repo, en logs ni en respuestas.
9. **Migraciones inmutables.** Nunca editar una migración ya mergeada: crear una nueva.
10. **Errores:** errores esperados → `apis.NewBadRequestError` / `NewForbiddenError`… con mensaje en español apto para el usuario; errores inesperados se propagan (nunca `_ = err`, nunca log-and-swallow). En frontend: errores esperados inline; inesperados a un `ErrorBoundary` global. Nunca `console.error` como única respuesta.
11. **Mobile-first y accesible.** Cada pantalla diseñada primero a 375 px, con estados de carga, vacío, error y datos. Objetivos táctiles ≥ 44 px.
12. **Sin dependencias nuevas sin justificar** en el cuerpo de la PR (qué, por qué, alternativa descartada, mantenimiento activo). Versiones fijadas en lockfiles.
13. **Sin `Co-Authored-By` de Claude** en commits ni PRs (misma convención que devops-toolkit).

## Comandos (los crea el bootstrap)

- `npm run dev` — backend Go (`server/`) + Vite (`web/`) en paralelo.
- `npm run validate` — gate completo: `gofmt -l`, `go vet`, `go test ./...`, `npm run lint`, `npm run typecheck`, `npm run test`, `npm run build`. **Lo mismo que ejecuta la CI.**
- `npm run e2e` — Playwright contra un servidor con datos semilla.

Slash commands (`.claude/commands/`): `/create-issue`, `/new-module`, `/triage`, `/implement-top-priority`, `/validate`. Detalle en `WORKFLOW.md`.

## Features y nuevas herramientas

- Feature existente: issue `type:feature`; herramienta/módulo nuevo: `/new-module`. Implementa solo con estado `ready` y dentro de sus criterios de aceptación.
- Antes de codificar, identifica patrones y contratos existentes; define el cambio mínimo, casos límite y pruebas. Si falta una decisión funcional, pregunta o marca `needs-info`; no inventes alcance.
- Módulo nuevo: especifica problema, usuarios, datos, pantallas/estados, permisos por casa, offline/push/integraciones, widget y dependencias. Respeta el contrato enchufable; no acoples módulos ni alteres el core sin aprobación explícita.
- Implementa por fases pequeñas: pruebas relevantes, cambio mínimo, documentación directamente afectada y validación. Cada colección nueva debe probar aislamiento entre casas. No añadas dependencias sin justificar.
- Si surge trabajo ajeno al issue, anótalo como issue nueva; no lo incorpores “ya que estás”.

## Equipo de agentes (`.claude/agents/`)

| Agente | Rol | Nunca |
|---|---|---|
| `organizer` | Triage, enriquecimiento de issues, especificación de módulos nuevos, plan por fases y sub-issues | Escribe código |
| `backend-dev` | Go/PocketBase: migraciones, API rules, rutas, hooks, tests Go (primero en rojo) | Toca `web/`; modifica tests para que pasen |
| `frontend-dev` | UX + React/TS: flujo → estados → componentes, PWA/offline, tests Vitest/Playwright | Toca `server/`; llama a URLs externas desde el navegador |
| `security-reviewer` | Gate previo a cada PR: auditoría del diff (solo lectura). Veredicto PASS / CHANGES REQUIRED | Escribe código de producto; rebaja un BLOCKER |

El hilo principal (tú) orquesta: elige la issue, lanza agentes, ejecuta `npm run validate`, abre la PR y para en cada gate humano.

## Delegación del propietario (28/11/2026)

El propietario **no ejecuta comandos ni slash commands**: Claude los ejecuta por él, sin pedir que los lance.
- **Sin pedir permiso:** `/triage`, `/validate`, enriquecer issues, preparar el plan por fases y las sub-issues de una épica, crear issues de trabajo descubierto (`unclassified`), crear etiquetas, ramas, commits, push y PRs.
- **Siempre con el "go" del propietario** (los gates siguen siendo suyos): pasar una issue a `ready` y empezar su implementación (`/implement-top-priority`); aprobar el plan por fases de una épica (gate 2). El propietario da el "go" en el chat y Claude pone la etiqueta.
- **Nunca:** hacer merge (gate 3 del propietario), forzar push a `main` ni cerrar issues sin PR mergeada.
- Cuando haya issues preparadas y listas para empezar, **avisar** al propietario con un resumen corto (qué se hará, en qué orden, decisiones pendientes) y esperar su "go".
- Comunicación en español y en términos de producto; los detalles técnicos, solo si los pide.

## Agentes y eficiencia

- Usa **Sonnet 5.5** para tareas sencillas, acotadas e independientes (documentación, tests locales, cambios mecánicos). Usa **Opus 5.5** para código complejo o de varias capas, diseño/arquitectura y cambios con alto riesgo. Si un modelo no está disponible, elige el equivalente disponible; no bloquees la tarea.
- Delega con objetivo, archivos/alcance y resultado esperado explícitos; asigna una sola tarea por agente y pide un resumen breve con archivos cambiados y validaciones. No delegues tareas triviales ni dupliques trabajo.
- Ahorra contexto: consulta primero `git status` y la estructura; busca símbolos con búsquedas específicas y lee solo los fragmentos necesarios. Carga `PRODUCT.md`, `WORKFLOW.md` y otras guías bajo demanda, no completas por rutina.
- Evita releer o repetir salidas, inspecciones y validaciones. Ejecuta las pruebas más pequeñas que cubran el cambio; amplía solo si fallan o el riesgo lo requiere. Resume resultados sin reproducir logs completos.
- Mantén diffs pequeños y precisos; reutiliza helpers y dependencias existentes. No generes planes, documentación ni abstracciones que el cambio no necesite.

## Anti-patrones

- Datos de un módulo sin campo `household` o con API rule `""` (pública).
- Lógica de negocio en el componente React o en el handler HTTP: va en un servicio del módulo.
- Copiar a `internal/platform/` o `src/ui/` algo que solo usa un módulo.
- Construir funcionalidades fuera del alcance de la issue ("ya que estaba…"): abre otra issue.
- Mezclar en una PR trabajo sin relación con la issue (las PRs pueden ser grandes: sin límite de líneas, decisión del propietario, 28/11/2026).
- Scraping de webs de supermercados, banca o cualquier integración de terceros sin issue aprobada que lo cubra explícitamente.
- Imprimir tokens, contraseñas, códigos de invitación o datos personales en logs o salidas de herramientas.
