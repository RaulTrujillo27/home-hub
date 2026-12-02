# Modelo de scoring

Criterios por dimensión en `.claude/context/triage-rubric.md`. Flujo en `docs/WORKFLOW.md` §3.

## Fórmula

```
priority_score = (impact × 2) + relevance + urgency − effort − risk
```

## Valores

| Dimensión | low / xs | medium / s | high / m | critical / l | xl |
|---|---|---|---|---|---|
| `impact` | 1 | 2 | 3 | 4 | — |
| `urgency` | 1 | 2 | 3 | 4 | — |
| `relevance` | 1 | 2 | 3 | — | — |
| `risk` | 1 | 2 | 3 | — | — |
| `effort` | 1 (`xs`) | 2 (`s`) | 3 (`m`) | 4 (`l`) | 5 (`xl`) |

## Bandas

| Score | Etiqueta |
|---|---|
| ≥ 8 | `priority:immediate` |
| 5–7 | `priority:high` |
| 2–4 | `priority:normal` |
| ≤ 1 | `priority:low` |

## Desempate (`/implement-top-priority`)

1. Mayor banda.
2. Menor esfuerzo.
3. Número de issue más antiguo (menor).

Las issues con `Depends on #N` abiertas, `needs-info`, `blocked` o `in-progress` no se eligen.

## Override log

Ajustes manuales del propietario sobre el scoring calculado.

| fecha | issue | dimensión | antes → después | motivo |
|---|---|---|---|---|
| 2026-12-01 | #10 | prioridad | normal (score 3) → immediate | El propietario la quiere como siguiente épica («a tope»); fases #139–#142 heredan `priority:immediate`. |
| 2026-12-02 | #157 | prioridad | low (score −1) → normal | El propietario quiere abordar ya el asistente con IA local; las fases #162–#165 heredan priority:normal. |
