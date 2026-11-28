Closes #

## Resumen
<!-- Qué cambia y por qué, en 2-4 líneas. Una fase = una PR (~500 líneas nuevas de código (sin contar tests) como máximo). -->

## Agentes usados
- [ ] organizer
- [ ] backend-dev
- [ ] frontend-dev
- [ ] security-reviewer (Verdict: PASS | CHANGES REQUIRED → resueltos)

## Rutas, colecciones y pantallas
| Tipo | Nombre | Detalle |
|---|---|---|
| Ruta API | `/api/m/<id>/…` | método, permisos |
| Colección | `<nombre>` | campos clave, API rules |
| Pantalla | `/h/:householdId/<id>` | estados: carga / vacío / error / datos / offline |

## Seguridad
- [ ] Toda colección nueva tiene `household` y API rules de pertenencia (ninguna regla `""`)
- [ ] **Test de aislamiento entre casas**: un usuario de otra casa no puede listar, ver, crear, editar ni borrar (fichero: `…`)
- [ ] Registro sigue cerrado (`users.createRule = null`)
- [ ] Peticiones externas solo vía `safehttp`
- [ ] Sin secretos ni códigos/tokens en repo, logs ni respuestas
- [ ] Sin dependencias nuevas, o justificadas abajo (qué, por qué, alternativa descartada, mantenimiento activo)

## Validación
- [ ] `npm run validate` en verde (gofmt, vet, go test, lint, typecheck, test, build)
- [ ] Tests escritos primero (RED → GREEN) y sin modificar tests para que pasen
- [ ] Mobile-first a 375 px y accesible (si hay UI)
- [ ] Documentación afectada actualizada (`docs/modules/<id>.md`, `CHANGELOG.md` si procede)

## Riesgo y rollback
- Riesgo: <bajo | medio | alto> — <por qué>
- Rollback: <revertir la PR; migración nueva que deshace; datos afectados>
