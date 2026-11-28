---
description: Elige la issue `ready` de mayor prioridad, la implementa con TDD, valida, pasa el security-reviewer y abre la PR (nunca hace merge)
argument-hint: [--issue N] [--dry-run]
---

Argumentos: `$ARGUMENTS`

Lee `docs/WORKFLOW.md` completo (obligatorio) y `CLAUDE.md` antes de empezar.

## Modo

- `--dry-run`: muestra la issue elegida, el plan, la rama y los agentes que se lanzarían, **sin cambiar de rama, sin editar ficheros y sin ningún comando de escritura de `gh`/`git`**.
- `--issue N`: salta la selección y usa esa issue (los hard stops siguen aplicando).

## 1. Selección (WORKFLOW §3)

1. `gh issue list --label ready --state open --json number,title,labels,createdAt`.
2. Descarta las que tengan `needs-info`, `blocked` o `in-progress`.
3. **Dependencias**: lee el cuerpo de cada candidata; por cada `Depends on #N`, comprueba con `gh issue view N --json state`. Si alguna está abierta, descarta la candidata.
4. Ordena: **mayor banda** (`priority:immediate` > `high` > `normal` > `low`) → **menor esfuerzo** (`effort:xs` < `s` < `m` < `l` < `xl`) → **número más antiguo**.
5. Si no queda ninguna, informa de por qué se descartó cada una y termina.
6. Presenta la elegida (número, título, banda, esfuerzo, criterios de aceptación) y **pide confirmación explícita al usuario** ("¿Implemento #N? sí / otra / cancelar"). Sin "sí", para.

## 2. Hard stops (parar e informar, sin continuar)

- La issue no está `ready`, está `needs-info`/`blocked`, o tiene dependencias abiertas.
- Cambios en autenticación, invitaciones, roles o API rules del núcleo **sin** que la issue lo diga explícitamente.
- Dependencia nueva no prevista en la issue.
- Más de ~500 líneas nuevas de código (sin contar tests) en una PR.
- Cambios en `deploy/`, CI o release no pedidos por la issue.

Estos se comprueban antes de empezar y de nuevo antes de abrir la PR. Si surge trabajo ajeno a la issue, anótalo como issue nueva `unclassified`; no lo incluyas.

## 3. Plan según esfuerzo

- `xs`/`s`: directo a implementación.
- `m`: plan interno por fases (breve, en la conversación).
- `l`/`xl`: lanza `organizer` para publicar plan y sub-issues por fase, y **para en el gate 2** hasta que el propietario apruebe. Se implementa una fase por PR.

## 4. Rama (WORKFLOW §7)

Desde `main` actualizada: `feat/<n>-<slug>`, `fix/<n>-<slug>`, `chore/<n>-<slug>`; fases: `feat/<modulo>-phase<N>-<slug>`. Marca la issue `in-progress` (`gh issue edit N --add-label in-progress`).

## 5. Implementación (TDD)

1. Lanza `backend-dev` y/o `frontend-dev` según el alcance, uno por tarea, con objetivo, ficheros y resultado esperado. Orden habitual: backend primero (RED → GREEN → refactor), después frontend con la API documentada.
2. Exige a cada agente el resumen final con ficheros, tests y validaciones.
3. Cada colección nueva debe traer su **test de aislamiento entre casas**; sin él, no se continúa.

## 6. Validación

Ejecuta `npm run validate` (gofmt, go vet, go test, lint, typecheck, test, build). Si falla, devuelve el fallo al agente correspondiente y repite; no modifiques tests para que pasen. Resume el resultado sin pegar logs completos.

## 7. Security review

Lanza `security-reviewer` sobre el diff contra `origin/main`. `CHANGES REQUIRED` con BLOCKER/HIGH: devuelve a los agentes, vuelve a validar y a revisar. No se abre la PR sin `Verdict: PASS` o sin BLOCKER/HIGH abiertos.

## 8. Commit, PR y cierre

1. Commits en inglés: `feat(#12): add rotating assignment to chores` (fases: `feat(chores): Phase 2 — UI de tareas`). **Sin `Co-Authored-By`.**
2. Push y `gh pr create` con el cuerpo según `.github/pull_request_template.md`: `Closes #N`, resumen, agentes usados, tabla de rutas/colecciones/pantallas, sección de seguridad (incluido el test de aislamiento), checklist de validación, riesgo y rollback. Justifica toda dependencia nueva.
3. Comenta en la issue con el enlace a la PR.
4. Vuelve a `main`.
5. Informa al usuario: PR abierta, a la espera del gate 3 (revisión y merge del propietario).

## Nunca

- **Nunca hacer merge** (`gh pr merge`) ni aprobar la propia PR; el merge solo cuando el propietario lo diga.
- Nunca saltar gates, `--no-verify`, ni `push --force` a `main`.
- Nunca poner `ready` ni cerrar la issue a mano.
