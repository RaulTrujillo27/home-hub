# Cómo crear un módulo

Guía paso a paso basada en el módulo real `board` (Tablón), que es la referencia: [`board.md`](board.md), `server/internal/modules/board/` y `web/src/modules/board/`. Antes de empezar, la especificación del módulo debe estar aprobada en una issue `ready` (`/new-module`). Diseño general: [ARCHITECTURE.md §5](../ARCHITECTURE.md#5-módulos-enchufables).

Regla de oro: **ningún módulo importa código interno de otro**. Si necesitas algo de otro módulo, ese módulo expone una interfaz pública (p. ej. `shopping.Service`) y tú lo declaras como dependencia.

## 1. Backend (`server/internal/modules/<id>/`)

1. **Paquete del módulo** (`<id>.go`): define `const ID = "<id>"` y un tipo `Module struct{}` que implementa `modules.Module` (`server/internal/modules/registry.go`): `ID()`, `Dependencies() []string` (ids de otros módulos, o `nil`) y `Register(app core.App) error` (aquí se enlazan hooks y rutas). Ver `board/board.go`.
2. **Migraciones** (`migrations.go`): se registran en el `init()` del paquete con `core.AppMigrations.Register(up, down, "<timestamp>_<id>_<algo>.go")`. Una migración ya mergeada no se edita: se crea otra.
   - Toda colección de datos lleva `household`: `RelationField` a `households`, `Required: true`, `MaxSelect: 1`, `CascadeDelete: true`.
   - Índice que empiece por `household` (`c.AddIndex(...)`).
   - Fechas en UTC (`AutodateField`); dinero en céntimos enteros.
3. **API rules**: parte siempre de `rules.ModuleMember("household", ID)` (`server/internal/core/rules`), que exige ser miembro de la casa **y** tener el módulo activo en ella. Úsala en list, view, create, update y delete y añade condiciones encima (autoría, `rules.OwnerOf("household")`, `@request.auth.platform_role = "admin"`…). Nunca una regla `""` (pública). En update, impide cambiar `household` (y `author` si procede), como en `board/migrations.go`.
4. **Acceso a datos**: lo normal es usar la API de registros de PocketBase (`/api/collections/<colección>/records`) protegida por las rules. Solo si necesitas lógica propia, crea rutas con `modules.Routes(se, ID)` (`server/internal/modules/routes.go`), que devuelve el grupo `/api/m/<id>/households/{householdId}` y ya responde 401 sin sesión, 403 sin membership y 403 con el módulo desactivado en esa casa. Estas rutas tienen un límite de 120 peticiones por minuto por persona (ver [core.md](core.md)). La lógica de negocio va en un servicio del módulo, no en el handler.
5. **Hooks y actividad**: para dejar rastro en el feed de la casa, llama a `activity.Record(app, household, actor, ID, "<action>", activity.Ref{Collection, ID}, "<resumen>")` (`internal/core/activity`) dentro de la misma transacción que el cambio (ver `recordNoteCreated` en `board/board.go`). El resumen (máx. 200 caracteres) solo lleva datos ya visibles para la casa: nada de tokens, códigos, emails ni contenido que pueda borrarse.
6. **Dependencias** entre módulos: decláralas en `Dependencies()`. `modules.RegisterAll` valida al arrancar ids duplicados, dependencias inexistentes y ciclos.
   - **Dependencias opcionales** (#161): si tu módulo usa el servicio público de otro **solo en las casas donde esté activo**, implementa además `OptionalDependencies() []string` (interfaz `modules.OptionalDependent`). Puedes importar su servicio público igual que una obligatoria (`TestModuleImports` admite ambas), pero activar tu módulo **no** lo activa y se puede desactivar aunque el tuyo siga activo. Antes de ofrecer algo, pregunta con `hubcore.ModuleEnabled(app, householdID, "<id>")` (`internal/core`); aun así, el servicio llamado vuelve a comprobar actor y módulo activo y responde 403 si está desactivado. `RegisterAll` valida también las opcionales (ids registrados, sin ciclos contando las dos clases, no declarar la misma como obligatoria y opcional) y las registra antes que tu módulo.
7. **Registro**: añade `<id>.Module{}` a la lista `registered` de `server/cmd/hub/main.go` (único punto de registro).

## 2. Frontend (`web/src/modules/<id>/`)

1. **Manifiesto** `module.ts`: exporta un `HubModule` (tipo en `web/src/modules/contract.ts`) con `id` (igual que el del servidor), `name`, `icon` (emoji), `description`, `dependencies`, `routes`, `Widget?`, `pendingChanges?` (solo módulos con datos sin conexión: cuántos cambios del usuario quedan sin enviar en el dispositivo, para avisar antes de cerrar sesión) y `navOrder`. Ver `board/module.ts` y `shopping/module.ts`.
2. **Rutas**: `routes: (parent) => [createRoute({ getParentRoute: () => parent, path: '/', component: Page })]`. El shell las monta bajo `/h/$householdId/<id>` y solo las renderiza si el módulo está activo en esa casa.
3. **Widget del panel** (opcional): componente `Widget({ householdId })`; el shell lo pinta dentro de su propio `ErrorBoundary`.
4. **API** (`api.ts`): usa el SDK `pocketbase` vía `pb` y claves de caché con `moduleKey(householdId, ID, ...)` (siempre bajo la casa, para no mezclar datos al cambiar de casa). Tras una mutación que registre actividad, invalida `activityKey(householdId)`. Errores esperados inline con `expectedMessage`; los inesperados van al `ErrorBoundary`.
5. **Imports permitidos**: solo `../contract` (manifiesto, `useHouseholdId`, `useHousehold`, `useMembership`, `usePerson`, fechas…), `src/ui` y `src/lib`; nunca otro módulo ni internos del core.
6. **UI**: mobile-first a 375 px, con estados de carga, vacío, error y datos; objetivos táctiles ≥ 44 px.
   - **Datos sin conexión** (solo si la issue lo pide): sigue el patrón de `shopping` ([`shopping.md`](shopping.md#sin-conexión-patrón-offline), [ARCHITECTURE §7](../ARCHITECTURE.md#7-offline-lista-de-la-compra-y-realtime)): base Dexie por usuario y casa, outbox con ids generados en el cliente y una ruta de sincronización idempotente en el servidor, conflictos resueltos en el servidor, nada de `/api` en el service worker, `pendingChanges` en el manifiesto y borrado de la base local al cerrar sesión y ante un 403. Añade un e2e Playwright con `context.setOffline(true)` (ver `web/e2e/shopping.spec.ts`).
7. **Registro**: añade el manifiesto a `modules` en `web/src/modules/index.ts` (único punto de registro).

## 3. Activación y desactivación

El estado vive en `household_modules` (por casa y `module_id`). Solo owners de la casa o el admin de plataforma lo cambian (`PUT /api/hub/households/{id}/modules/{moduleId}`):

- **Activar** un módulo activa también, en la misma transacción, sus dependencias inactivas.
- **Desactivar** se rechaza (400, nombrando los módulos) si otro módulo activo depende de él (las dependencias opcionales no cuentan).
- **Datos conservados, acceso bloqueado**: con el módulo desactivado sus datos no se pueden leer ni cambiar (ni por `/api/m` ni por `/api/collections/...`), pero no se borran y reaparecen al reactivarlo. Su historial de actividad también reaparece.
- Cada cambio deja un evento núcleo (`module_enabled` / `module_disabled`).

## 4. Tests obligatorios

Sin estos tests la PR no se abre (escríbelos primero, en rojo):

- **Aislamiento entre casas** con `coretest.AssertIsolation` (`server/internal/core/coretest`): un usuario de otra casa no puede **list / view / create / update / delete** ni mover un registro entre casas. Ejemplo: `TestBoardNotesIsolation` en `board/board_test.go`.
- **Módulo desactivado**: con el módulo apagado en la casa, nadie lee ni modifica los datos (ejemplo: `TestBoardDisabledBlocksNotes`). Si hay rutas `/api/m`, comprueba igualmente 401/403.
- Permisos propios, validación de campos y evento de actividad (`TestBoardNotePermissions`, `TestBoardNoteValidation`, `TestBoardNoteCreatedActivity`).
- Frontend: Vitest + Testing Library de la página y el widget con sus estados (`board/board.test.tsx`).
- Documenta el módulo en `docs/modules/<id>.md` (datos, permisos, API, actividad, fuera de alcance), como `board.md`.

## 5. Checklist

- [ ] Issue `ready` y `docs/modules/<id>.md`.
- [ ] Colecciones con `household` obligatorio y rules basadas en `rules.ModuleMember`.
- [ ] Tests de aislamiento y de módulo desactivado en verde.
- [ ] `Dependencies()` y `dependencies` del manifiesto coinciden; sin imports entre módulos.
- [ ] Eventos de actividad sin datos sensibles.
- [ ] Registrado en `cmd/hub/main.go` y en `web/src/modules/index.ts`.
- [ ] Estados de carga, vacío, error y datos a 375 px.
- [ ] Sin dependencias nuevas sin justificar; URLs externas solo desde el backend con `safehttp`.
- [ ] `npm run validate` en verde.
