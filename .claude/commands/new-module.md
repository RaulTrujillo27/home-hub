---
description: Propone una herramienta/módulo nuevo para las casas con entrevista, preview obligatoria y confirmación explícita
argument-hint: "<idea del módulo>"
---

Vas a crear una issue `type:new-module` para Hub Familiar. Idea del usuario: `$ARGUMENTS`

Lee `docs/WORKFLOW.md` §4, `docs/PRODUCT.md` §6 (contrato de módulo) y `.claude/context/triage-rubric.md`.

## Paso 1 — Entrevista (UN solo mensaje)

Haz **todas** las preguntas juntas, numeradas, y espera la respuesta:

1. Problema que resuelve y cómo se resuelve hoy (ejemplo: "hoy apuntamos las tareas en un grupo de WhatsApp").
2. Quién la usa dentro de la casa (owner, admin, miembro) y qué puede hacer cada rol.
3. Pantallas clave y qué ve el usuario en cada una.
4. Datos que maneja (qué se guarda, cuáles son personales o sensibles).
5. ¿Necesita offline, push, integraciones externas o IA? (las externas pasan por `safehttp` y exigen issue aprobada).
6. Widget en el panel de la casa: qué muestra y qué acción rápida ofrece.
7. Dependencias de otros módulos (solo vía su servicio público) e `id` propuesto del módulo.
8. Fuera de alcance de la primera versión.

## Paso 2 — Rubric

Aplica `.claude/context/triage-rubric.md`. Un módulo nuevo suele ser `effort:l` o `xl`; indica que `/triage` lo partirá en fases (backend con tests de aislamiento → frontend → pulido).

## Paso 3 — Preview obligatoria

Muestra, sin crear nada:

```
Título: Módulo <id>: <nombre corto>
Etiquetas: unclassified, type:new-module, module:<id>
Scoring: impact=<…> relevance=<…> urgency=<…> effort=<…> risk=<…> → score <N> → priority:<banda>
Cuerpo:
<Problema / Usuarios y roles / Pantallas / Datos / Offline-push-integraciones / Widget / Dependencias / Fuera de alcance / Depends on #N>
```

Pregunta: "¿Creo la issue? (sí / ajustar / cancelar)".

## Paso 4 — Creación

Solo tras un **"sí" explícito**:
1. Crea con `gh label create` las etiquetas que falten (incluida `module:<id>`).
2. `gh issue create` con título, cuerpo y etiquetas.
3. Devuelve la URL. Siguiente paso: `/triage` (el `organizer` redactará la especificación del módulo).

## Hard stops

- Sin "sí" explícito, ningún comando de escritura de `gh`.
- Nunca poner `ready` ni `triaged`.
- Nunca proponer que el módulo modifique otro módulo o el core: si lo necesita, se anota como issue aparte para ampliar el servicio público del otro.
- Nunca aceptar scraping de supermercados, banca ni integraciones de terceros sin que la issue las cubra explícitamente.
- Si falta una decisión funcional, no inventes: pregunta o marca `needs-info`.
- Sin `Co-Authored-By` ni firma de Claude. Sin secretos ni datos personales.
