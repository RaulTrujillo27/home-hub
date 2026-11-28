# Bootstrap (primera sesión)

Objetivo: dejar el repositorio listo para trabajar **por issues** y cargar el backlog inicial. No escribir código de producto en esta fase salvo el esqueleto que compila.

Confirma con el propietario cada paso que cree algo fuera del disco (repo remoto, etiquetas, issues).

## Paso 0 — Comprobar entorno
Git, `gh` autenticado (`gh auth status`), Go ≥ 1.23, Node LTS ≥ 22, Docker (opcional en local). Windows es el sistema del propietario: los scripts deben funcionar en PowerShell (usar npm scripts / `go run` en lugar de bash-only).

## Paso 1 — Repo
1. `git init`, `.gitignore` (Go, Node, `pb_data/`, `.env`, `dist/`), `.env.example`, `README.md` corto, `CHANGELOG.md`.
2. Crear repo **privado** en GitHub (preguntar nombre) y proteger `main`.

## Paso 2 — Tooling del flujo de trabajo (PR 1: `chore: workflow bootstrap`)
1. `.claude/agents/`: `organizer.md`, `backend-dev.md`, `frontend-dev.md`, `security-reviewer.md` según `docs/WORKFLOW.md` §5 (frontmatter `name`, `description`, `tools`, `model`).
2. `.claude/commands/`: `create-issue.md`, `new-module.md`, `triage.md`, `implement-top-priority.md`, `validate.md` según §6. Los de `devops-toolkit` (`IdeaProjects/devops-toolkit/.claude/commands/`) son la referencia de estilo: entrevista en un mensaje, preview obligatoria, confirmación explícita, hard stops.
3. `.claude/context/triage-rubric.md` (criterios para puntuar cada dimensión con ejemplos de este dominio) y `docs/scoring-model.md` (fórmula + override log).
4. `.github/ISSUE_TEMPLATE/`: `bug.yml`, `feature.yml`, `new-module.yml`, `tech-debt.yml` (todas añaden `unclassified`), `config.yml` (sin issues en blanco), `pull_request_template.md`.
5. Script idempotente `scripts/labels.ps1` que crea todas las etiquetas de §2 con `gh label create --force`.

## Paso 3 — Esqueleto que compila (PR 2: `chore: project skeleton`)
- `server/`: `go mod init`, PocketBase como framework, `cmd/hub/main.go` que arranca y sirve `web/dist` embebido, registro vacío de módulos, `internal/platform/safehttp` con tests.
- `web/`: Vite + React + TS + Tailwind + TanStack Router/Query + `vite-plugin-pwa`, ESLint, Vitest, Playwright, página "Hola casa".
- Root `package.json` con `dev`, `validate`, `e2e`.
- `.github/workflows/ci.yml` que ejecuta `npm run validate` en cada PR.
- `deploy/Dockerfile` multi-stage (build web → build Go → imagen mínima), `deploy/compose.yaml` con volumen `pb_data`.

## Paso 4 — Backlog inicial
Crear (con preview y confirmación) estas épicas como issues `unclassified`, con `Depends on`. Luego `/triage` para puntuarlas y que el `organizer` cree las sub-issues por fase de cada épica cuando toque implementarla.

| # | Épica | Depende de | Contenido (resumen; detalle en `docs/PRODUCT.md`) |
|---|---|---|---|
| E1 | `module:core` Identidad, invitaciones y casas | — | §2–§5 y `ARCHITECTURE.md` §3: colecciones núcleo, login OTP por email (SMTP), el admin crea casas y añade miembros por email, códigos de creación de casa (`/api/hub/join`), enlace de acceso de emergencia, perfiles global y por casa, selector de casa, ajustes de casa, panel de admin, roles owner/member, tests de aislamiento |
| E2 | `module:core` Shell, panel y registro de módulos | E1 | Contrato §6 (Go + TS), activar/desactivar módulos por casa, panel con widgets, feed de actividad, PWA instalable + guía iOS |
| E3 | `area:deploy` Despliegue gratuito y backups | E2 | Docker, Tailscale Funnel (opción A), backup S3 programado, `deploy/RESTORE.md` probado |
| E4 | `module:shopping` Lista de la compra offline | E2 | §7.1 completo incluido outbox offline |
| E5 | `module:chores` Tareas del hogar | E2 | §7.2 |
| E6 | `module:expenses` Gastos compartidos | E2 | §7.3 |
| E7 | `module:meals` Menú y recetas | E4 | §7.4 incluido import JSON-LD con `safehttp` |
| E8 | `area:pwa` Notificaciones push | E2 | Web Push VAPID, preferencias, recordatorios de `chores`, avisos de `expenses`/`shopping` |
| E9 | `area:mobile` App nativa con Capacitor | E4 | Android APK primero; iOS condicionado a la decisión de pagar Apple Developer |

Las ideas del roadmap (`docs/PRODUCT.md` §10) **no** se crean ahora: el propietario las propondrá con `/new-module`.

## Hecho cuando
- CI verde en `main` con el esqueleto.
- Agentes y comandos presentes y probados con `/create-issue --dry-run` o equivalente.
- Etiquetas creadas y épicas E1–E9 en GitHub con estado `triaged`, esperando el `ready` del propietario.
