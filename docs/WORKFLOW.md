# Flujo de trabajo por issues

Adaptado del flujo de `devops-toolkit` (triage con scoring → gate humano → implementación por agentes con TDD → security review → PR → merge humano), simplificado a 4 agentes.

## 1. Ciclo de vida

```
Idea / bug / nueva herramienta
   │  /create-issue  o  /new-module   (o formulario de GitHub)
   ▼
[unclassified] ──/triage──► organizer clasifica + puntúa + enriquece ──► [triaged]
   │
   ▼  👤 GATE 1: el propietario revisa y pone `ready` (o ajusta y anota por qué)
[ready]
   │  /implement-top-priority  [--issue N]
   ▼
 effort xs/s ───────────────────────────────┐
 effort m    → plan interno por fases        │
 effort l/xl → organizer publica plan +      │
               sub-issues por fase           │
               👤 GATE 2: aprobación del plan │
   ▼                                         ▼
 por cada fase/issue:  rama → RED (tests) → GREEN → refactor → npm run validate
                       → security-reviewer (BLOCKER/HIGH resueltos) → PR  [in-progress]
   ▼
 👤 GATE 3: el propietario revisa y hace merge  → issue cerrada
```

Reglas:
1. Ninguna issue pasa a implementación sin triage y sin `ready`.
2. Los agentes **no hacen merge** ni se auto-aprueban.
3. Si la especificación es ambigua: etiqueta `needs-info`, comenta las preguntas y para. No adivinar.
4. Una fase = una PR. Si una PR supera ~500 líneas nuevas de código (sin contar tests), dividir. Los tests no cuentan para el límite (decisión del propietario, 28/11/2026), pero cada línea de test debe aportar.
5. Todo lo que se descubre fuera de alcance → nueva issue `unclassified`, no se mete en la PR actual.

## 2. Etiquetas

| Grupo | Valores |
|---|---|
| Estado | `unclassified`, `triaged`, `ready`, `in-progress`, `needs-info`, `blocked` |
| Tipo | `type:bug`, `type:feature`, `type:new-module`, `type:chore`, `type:tech-debt`, `type:security` |
| Módulo | `module:core`, `module:shopping`, `module:chores`, `module:expenses`, `module:meals`, `module:<nuevo>` , `area:pwa`, `area:deploy`, `area:mobile`, `area:workflow` |
| Scoring | `impact:low|medium|high|critical`, `relevance:low|medium|high`, `urgency:low|medium|high|critical`, `effort:xs|s|m|l|xl`, `risk:low|medium|high` |
| Prioridad | `priority:immediate|high|normal|low` |

## 3. Scoring (igual que devops-toolkit)

```
priority_score = (impact × 2) + relevance + urgency − effort − risk
```
impact/urgency: low 1 · medium 2 · high 3 · critical 4 — relevance/risk: low 1 · medium 2 · high 3 — effort: xs 1 · s 2 · m 3 · l 4 · xl 5

Bandas: ≥ 8 `immediate` · 5–7 `high` · 2–4 `normal` · ≤ 1 `low`.
Cada clasificación deja un comentario con los valores, la fórmula y una línea de justificación por dimensión. Los ajustes manuales se registran en `docs/scoring-model.md` (override log).

Selección en `/implement-top-priority`: mayor banda → menor esfuerzo → número más antiguo. Respetar `Depends on #N`: no elegir issues cuyas dependencias estén abiertas.

## 4. Nuevas herramientas (`/new-module`)

El propietario puede proponer en cualquier momento una nueva herramienta para las casas. Flujo:
1. `/new-module "<idea>"` (o formulario `new-module.yml`): entrevista en un solo mensaje — problema que resuelve, quién la usa, pantallas clave, datos que maneja, ¿necesita offline / push / integraciones externas / IA?, widget en el panel, dependencias de otros módulos.
2. Se crea una issue `type:new-module` + `unclassified` con preview previa y confirmación explícita.
3. En `/triage`, el `organizer` redacta la **especificación del módulo** como comentario: colecciones y campos, API rules, rutas, pantallas y estados, widget, eventos de actividad, push, riesgos de seguridad/privacidad, fases. Normalmente `effort:l` → plan con sub-issues:
   - Fase 1: backend (migraciones + reglas + servicio + tests de aislamiento entre casas)
   - Fase 2: frontend (manifiesto de módulo, rutas, pantallas, widget)
   - Fase 3: pulido (push, offline si aplica, e2e, `docs/modules/<id>.md`)
4. Un módulo nuevo **nunca** modifica otro módulo salvo a través de su servicio público; si lo necesita, se crea una issue aparte para ampliar ese servicio.

## 5. Agentes (`.claude/agents/`)

### `organizer` (model: opus)
Triage mecánico (rubric + scoring + etiquetas), comentario "Análisis de requisitos" (criterios de aceptación verificables, casos límite, impacto en aislamiento entre casas, offline, accesibilidad), especificación de módulos nuevos, plan por fases con diagrama Mermaid y sub-issues `[Fase N] …` con `Depends on #`. Herramientas: Read, Grep, Glob, Bash (`gh`). **No escribe código.**

### `backend-dev`
Go + PocketBase. Empieza escribiendo tests que fallan (RED) a partir de los criterios de aceptación — incluido siempre el test de aislamiento entre casas para cada colección nueva — y luego el código mínimo para pasarlos (GREEN) y refactor. Lógica en servicios del módulo; handlers finos. **No toca `web/`. No modifica tests para hacerlos pasar** (si un test es incorrecto, lo explica y lo corrige en un commit separado justificado).

### `frontend-dev`
UX primero: flujo → estados (carga / vacío / error / datos / offline) → componentes, diseñado a 375 px. React + TS + TanStack Query; tests Vitest de lógica y componentes, Playwright para flujos críticos. Consume solo la API documentada por `backend-dev`. **No toca `server/`.**

### `security-reviewer` (model: opus, solo lectura)
Gate antes de cada PR. Revisa solo el diff contra `origin/main`. Checklist:
- Toda colección con `household` y API rules de pertenencia; existe test de aislamiento entre casas. Regla vacía/pública = BLOCKER.
- Registro sigue cerrado; tokens/códigos hasheados, con caducidad y usos; no se filtran en logs ni respuestas.
- Cambios de rol: un miembro no puede escalarse; nadie puede quitar al owner salvo transferencia.
- Peticiones externas solo vía `safehttp` (SSRF). Subida de ficheros: tipo y tamaño limitados.
- Sin secretos en repo, logs ni respuestas. Dependencias nuevas justificadas y fijadas.
- Errores sin tragar; sin datos de otra casa en mensajes de error.
- Service worker: no cachea respuestas autenticadas de otro usuario al cambiar de sesión (limpiar caches/IndexedDB al hacer logout).
Salida: `Verdict: PASS | CHANGES REQUIRED` + hallazgos `[BLOCKER|HIGH|MEDIUM|LOW] fichero:línea — problema — arreglo`. BLOCKER/HIGH se resuelven antes de abrir la PR.

Protocolo: traspasos explícitos ("🔴 Tests en rojo, paso a backend-dev"); el hilo principal orquesta y nunca salta gates.

## 6. Comandos (`.claude/commands/`)

| Comando | Qué hace |
|---|---|
| `/create-issue [pista]` | Entrevista (tipo + descripción → preguntas específicas del tipo, todas en un mensaje) → aplica rubric → **preview** con título, etiquetas, scoring y cuerpo → solo con "sí" crea la issue (crea etiquetas que falten) |
| `/new-module "<idea>"` | Igual que el anterior, especializado en herramientas nuevas (§4) |
| `/triage [--issue N] [--dry-run]` | Clasifica las `unclassified`, lanza `organizer` para enriquecer, deja `triaged` |
| `/implement-top-priority [--issue N] [--dry-run]` | Elige issue `ready` (§3), confirma con el usuario, plan si effort ≥ l, rama, RED → GREEN → refactor, `npm run validate`, `security-reviewer`, commit, PR, comenta en la issue, vuelve a `main` |
| `/validate` | Ejecuta `npm run validate` y resume fallos |

### Hard stops de `/implement-top-priority` (parar e informar)
- La issue no está `ready` o está `needs-info`/`blocked`, o tiene dependencias abiertas.
- Cambios en autenticación, invitaciones, roles o API rules del núcleo **sin** que la issue lo diga explícitamente.
- Dependencia nueva no prevista en la issue.
- Más de ~500 líneas nuevas de código (sin contar tests) en una PR.
- Cambios en `deploy/`, CI o release no pedidos por la issue.

## 7. Git

- Repo privado en GitHub, rama `main` protegida (PR obligatoria, CI verde).
- Ramas: `feat/<n>-<slug>`, `fix/<n>-<slug>`, `chore/<n>-<slug>`, fases `feat/<modulo>-phase<N>-<slug>`.
- Commits: `feat(#12): add rotating assignment to chores` · fases `feat(chores): Phase 2 — UI de tareas`. Sin `Co-Authored-By`.
- PR: `Closes #N`, resumen, agentes usados, tabla de rutas/colecciones/pantallas, sección de seguridad, checklist de validación, riesgo y rollback. Plantilla en `.github/pull_request_template.md`.
- Merge con `gh pr merge N --squash --delete-branch` **solo cuando el propietario lo diga**.
- Versionado semántico con tag `vX.Y.Z` y `CHANGELOG.md` (PATCH fix · MINOR módulo o pantalla nueva · MAJOR cambio incompatible de datos/despliegue).
