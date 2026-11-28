---
description: Ejecuta el gate completo `npm run validate` y resume los fallos
argument-hint: (sin argumentos)
---

Ejecuta el gate completo del proyecto, el mismo que la CI. Argumentos ignorados: `$ARGUMENTS`

1. Si no existen `server/` ni `web/` o falta `package.json` en la raíz, informa de que el esqueleto aún no está creado y termina.
2. Ejecuta `npm run validate` (gofmt -l, go vet, go test ./..., lint, typecheck, test, build).
3. Si todo pasa: responde "validate OK" con una línea por etapa.
4. Si falla, resume **sin pegar logs completos**:
   - Etapa que falló (gofmt, vet, go test, lint, typecheck, test, build).
   - Por cada fallo: `fichero:línea — causa — arreglo sugerido`.
   - Qué comando ejecutar para repetir solo esa etapa.
5. No modifiques código ni tests por tu cuenta; si el usuario pide arreglar, hazlo en una petición aparte y sin editar tests para que pasen.
