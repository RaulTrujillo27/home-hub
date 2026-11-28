---
description: Crea una issue (bug, feature, chore, tech-debt, security) con entrevista, preview obligatoria y confirmación explícita
argument-hint: [pista de la idea o del problema]
---

Vas a crear una issue en GitHub para Hub Familiar. Pista del usuario: `$ARGUMENTS`

Lee `docs/WORKFLOW.md` (§2 etiquetas, §3 scoring) y `.claude/context/triage-rubric.md` antes de empezar.

## Paso 1 — Entrevista (UN solo mensaje)

Si la pista no basta, haz **todas** las preguntas en un único mensaje, numeradas, y espera la respuesta. No hagas preguntas por goteo.

Comunes:
1. Tipo: `bug`, `feature`, `chore`, `tech-debt` o `security`.
2. Descripción en una o dos frases.
3. Módulo/área afectada: `module:core|shopping|chores|expenses|meals|<nuevo>` o `area:pwa|deploy|mobile|workflow`.
4. ¿Depende de otra issue (`Depends on #N`)?

Según el tipo:
- **bug**: pasos para reproducir, resultado esperado vs. obtenido, dispositivo/navegador, ¿afecta a datos de otra casa o a la sesión?
- **feature**: quién la usa, qué cambia en pantalla, criterios de aceptación deseados, ¿offline/push?, ¿toca roles, invitaciones o API rules?
- **chore / tech-debt**: qué se quiere limpiar o actualizar, riesgo si no se hace, ¿hay dependencia nueva?
- **security**: qué se expone, a quién afecta, ¿hay prueba o reproducción?, ¿urgencia por exposición actual?

Si el usuario describe un módulo o herramienta nueva, redirígelo a `/new-module`.

## Paso 2 — Rubric

Aplica `.claude/context/triage-rubric.md` y puntúa `impact`, `relevance`, `urgency`, `effort`, `risk`. Calcula `priority_score = (impact × 2) + relevance + urgency − effort − risk` y la banda (`docs/scoring-model.md`).

## Paso 3 — Preview obligatoria

Muestra, sin crear nada:

```
Título: <imperativo, ≤ 70 caracteres>
Etiquetas: unclassified, type:<…>, <module|area>:<…>
Scoring: impact=<…> relevance=<…> urgency=<…> effort=<…> risk=<…> → score <N> → priority:<banda>
Cuerpo:
<Contexto / Criterios de aceptación (checklist) / Fuera de alcance / Depends on #N>
```

Pregunta: "¿Creo la issue? (sí / ajustar / cancelar)".

## Paso 4 — Creación

Solo tras un **"sí" explícito** en esta conversación:
1. Comprueba etiquetas con `gh label list`; crea las que falten con `gh label create`.
2. `gh issue create --title … --body … --label …`. La issue nace `unclassified`: el scoring queda en el cuerpo como propuesta; el triage oficial lo hace `/triage`.
3. Devuelve la URL y recuerda el siguiente paso (`/triage`).

## Hard stops

- Sin "sí" explícito, no se llama a ningún comando de escritura de `gh`.
- Nunca poner `ready` ni `triaged`.
- Nunca crear la issue si falta tipo, descripción o criterios de aceptación: pregunta o marca `needs-info`.
- Nunca incluir secretos, tokens, códigos de invitación ni datos personales en el cuerpo.
- Si ya existe una issue equivalente (`gh issue list --search`), muéstrala y pregunta antes de duplicar.
- Sin `Co-Authored-By` ni firma de Claude en el cuerpo.
