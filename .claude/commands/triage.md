---
description: Clasifica y puntúa las issues `unclassified` lanzando al organizer; las deja `triaged`
argument-hint: [--issue N] [--dry-run]
---

Argumentos: `$ARGUMENTS`

Lee `docs/WORKFLOW.md` §1–§4, `.claude/context/triage-rubric.md` y `docs/scoring-model.md`.

## Modo

- `--dry-run`: muestra qué se haría (etiquetas, scoring, comentarios) **sin ejecutar ningún comando de escritura de `gh`** (`edit`, `comment`, `create`, `label create`). Solo lecturas (`gh issue list|view`, `gh label list`).
- `--issue N`: procesa solo esa issue. Sin él, todas las `unclassified`.

## Procedimiento

1. Obtén las issues: `gh issue list --label unclassified --state open --json number,title,labels,body` (o `gh issue view N`). Si no hay ninguna, informa y termina.
2. Para cada issue, lanza el agente `organizer` con: número, objetivo (triage + análisis de requisitos; especificación si es `type:new-module`; plan y sub-issues si el effort es `l` o `xl`), ficheros de referencia y resultado esperado. Una issue por agente.
3. Recoge el resultado de cada una y muestra una **tabla resumen**: `# | título | tipo | módulo | I/R/U/E/R | score | banda | comentarios`.
4. Salvo `--dry-run`, el `organizer` aplica etiquetas (`triaged`, scoring, `priority:*`, quita `unclassified`) y publica sus comentarios. Si falta información: `needs-info` y preguntas.
5. Si el `organizer` propone un plan con sub-issues (effort `l`/`xl`), **para**: indica que el plan necesita aprobación del propietario (gate 2) antes de crear las sub-issues.
6. Termina recordando el gate 1: el propietario revisa y pone `ready`; los ajustes manuales se anotan en `docs/scoring-model.md` (override log).

## Hard stops

- Nunca poner `ready`, `in-progress` ni cerrar issues.
- Nunca puntuar sin aplicar la rubric ni sin comentario con valores, fórmula y justificación por dimensión.
- Nunca escribir código ni tocar el repo; solo `gh` y comentarios.
- Nunca crear sub-issues antes de la aprobación del plan.
- Si la especificación es ambigua: `needs-info` y para; no adivinar.
- En `--dry-run`, cero escrituras.
