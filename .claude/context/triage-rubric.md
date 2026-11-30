# Rúbrica de triage

Criterios para puntuar cada dimensión de una issue. Valores numéricos y fórmula en `docs/scoring-model.md`. Puntúa lo que ocurre **si la issue no se hace**, salvo `effort` y `risk`, que miden **hacerla**. Ante la duda entre dos niveles, elige el más alto en `risk` y el más bajo en `urgency`, y justifícalo.

## Impact — daño o valor para los usuarios

| Nivel | Significado | Ejemplos de este dominio |
|---|---|---|
| `low` | Molestia menor o mejora cosmética; casi nadie lo nota | Cambiar el icono por defecto de una lista; texto de un botón poco claro |
| `medium` | Una función útil falla o falta para parte de los usuarios, hay alternativa | No se puede reordenar categorías de la lista de la compra; el historial de `chores` no muestra una marca nueva hasta recargar |
| `high` | Una función principal queda inutilizable o los datos salen erróneos para muchas casas | La lista de la compra offline pierde ítems al sincronizar; el informe de `expenses` no cuadra con la suma de los gastos del mes |
| `critical` | Fuga entre casas, pérdida de datos, registro abierto, app inaccesible | Un usuario de otra casa puede listar gastos (aislamiento roto); `/api/hub/join` acepta códigos caducados; el backup no restaura |

## Relevance — encaje con el producto y el roadmap

| Nivel | Significado | Ejemplos |
|---|---|---|
| `low` | Periférico o especulativo; no está en el MVP ni bloquea nada | Tema oscuro personalizable por casa; perfiles para mascotas (futuro, `docs/PRODUCT.md` §2) |
| `medium` | Mejora un módulo existente o reduce deuda con beneficio claro | Autocompletado con el histórico de la casa en `shopping`; vista "por miembro" en `chores` |
| `high` | Núcleo del MVP o prerrequisito de otras issues | Invitaciones por enlace/QR; selector de casa; contrato de módulo; tests de aislamiento entre casas |

## Urgency — cuánto cuesta esperar

| Nivel | Significado | Ejemplos |
|---|---|---|
| `low` | Puede esperar meses sin consecuencias | Exportar `meals` a PDF |
| `medium` | Conviene en las próximas iteraciones; esperar genera fricción | Recordatorio push de tareas del día (hasta entonces se abre la app a mano) |
| `high` | Bloquea otras issues o hay un plazo cercano | La épica E1 bloquea E2–E9; una casa real empieza a usar la compra la semana próxima |
| `critical` | Daño activo ahora o riesgo de seguridad explotable | Token de invitación visible en logs de producción; fallo que impide iniciar sesión a todos |

## Effort — trabajo necesario (menor es mejor)

| Nivel | Significado | Ejemplos |
|---|---|---|
| `xs` | Menos de 1 hora, un fichero, sin migración | Corregir un mensaje de error en español en `/api/hub/join` |
| `s` | Hasta medio día, un área, tests sencillos | Añadir el campo `note` a un ítem de la compra con su test |
| `m` | 1–3 días, backend y frontend acotados, 1 colección | Historial de tareas completadas en `chores` |
| `l` | Una semana o más, varias capas, plan por fases | Módulo `expenses` con categorías, informe mensual y anual y exportación CSV |
| `xl` | Varias semanas, transversal o con decisión de arquitectura | Offline-first con outbox idempotente y resolución de conflictos; envoltura nativa con Capacitor |

## Risk — probabilidad y coste de romper algo al hacerla (menor es mejor)

| Nivel | Significado | Ejemplos |
|---|---|---|
| `low` | Cambio aislado, bien cubierto, fácil de revertir | Ajustar estilos de la tarjeta de miembro en "La casa" |
| `medium` | Toca datos o flujos compartidos; requiere migración nueva o rollback cuidadoso | Nueva colección con `household` y sus API rules; añadir `recurrence` a `chores` |
| `high` | Toca autenticación, invitaciones, roles, API rules del núcleo, `safehttp`, service worker, dinero, `deploy/` o migraciones con datos existentes | Cambiar la regla de pertenencia a casas; transferencia de propiedad del owner; caché del service worker y limpieza al logout; importar recetas desde URL (SSRF) |

## Notas de aplicación

- Cualquier issue que pueda romper el aislamiento entre casas: `risk:high` como mínimo; si el fallo ya existe, `impact:critical`.
- Un bug de seguridad explotable hoy: `urgency:critical`, `type:security`.
- Tipo `type:new-module`: normalmente `effort:l`, `relevance` según el roadmap, `risk:medium` o `high`.
- Cada puntuación se justifica en una línea por dimensión en el comentario de triage.
