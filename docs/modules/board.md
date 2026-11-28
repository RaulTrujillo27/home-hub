# Tablón (`board`)

Notas cortas que comparte una casa ("Hay pan en el congelador", "El viernes viene el fontanero"). Primer módulo real; sirve de referencia para crear los siguientes. Sin dependencias. Código en `server/internal/modules/board/` (y `web/src/modules/board/` en la fase web).

## Datos

Colección `board_notes`:

| Campo | Tipo | Notas |
|---|---|---|
| `household` | relación a `households` | obligatoria, `cascadeDelete` |
| `author` | relación a `users` | obligatoria; quien la crea |
| `text` | texto | 1–500 caracteres, no solo espacios |
| `color` | select | `yellow`, `green`, `blue`, `pink`, `purple`, `gray` (obligatorio) |
| `pinned` | bool | fijada arriba |
| `created` / `updated` | fecha (UTC) | automáticas |

## Permisos

Todas las reglas parten de `rules.ModuleMember("household", "board")`: hay que ser miembro de la casa **y** tener el Tablón activado en ella. Con el módulo desactivado nadie puede leer ni cambiar las notas, pero no se borran.

| Acción | Quién |
|---|---|
| Ver y listar | cualquier miembro |
| Crear | cualquier miembro, siempre como autor (`author` = quien llama) |
| Editar texto o color | solo el autor |
| Fijar / desfijar | cualquier miembro |
| Borrar | el autor, un owner de la casa o el admin de plataforma si es miembro |

El autor y la casa de una nota no se pueden cambiar.

## API

No tiene rutas propias: se usa la API de registros de PocketBase.

- Listar: `GET /api/collections/board_notes/records?filter=household="<id>"&sort=-pinned,-created&expand=author`
- Crear: `POST /api/collections/board_notes/records` con `{ household, author, text, color, pinned? }`
- Editar / fijar: `PATCH /api/collections/board_notes/records/<noteId>` con `{ text?, color? }` (autor) o `{ pinned }` (cualquiera)
- Borrar: `DELETE /api/collections/board_notes/records/<noteId>`

Una petición no permitida responde 400 al crear y 404 al ver, editar o borrar (PocketBase no distingue "no existe" de "no puedes").

## Actividad

Al crear una nota se registra, en la misma transacción, el evento `note_created` (`module_id = "board"`, `ref_collection = "board_notes"`, `ref_id` = id de la nota) con el resumen "Ha publicado una nota en el tablón". El resumen no copia el texto, para que no quede nada de una nota borrada.

## Fuera de alcance

Imágenes, comentarios, recordatorios y tiempo real.
