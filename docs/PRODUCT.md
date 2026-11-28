# Hub Familiar — especificación de producto

Versión 1 · 28/11/2026. Sustituye al "plan técnico v2" (enfoque híbrido Mealie + Actual + PocketBase), que se descartó porque cada app de terceros trae su propio modelo de usuarios y de "hogar", y el centro de este producto es justo eso: **una identidad, varias casas, apps dentro de cada casa**. De aquel plan se conservan: PocketBase, la prudencia con scraping y banca, el MCP como idea futura y la disciplina de backups.

---

## 1. Visión

> "Me descargo la app con mi pareja y creamos nuestra casa. Mis padres tienen la suya. Se la paso a unos amigos y tienen la suya. Dentro, cada uno sabe quién es quién y usamos las herramientas que nos sirvan."

Principios:
- **Privado y por invitación.** No es un SaaS abierto: el administrador de la plataforma reparte códigos.
- **Casas aisladas.** Lo de una casa nunca se ve desde otra.
- **Modular.** Cada herramienta es un módulo activable por casa. Se proponen nuevas herramientas mediante issues (`/new-module`).
- **Gratis de operar.** Infraestructura 0 €; los costes opcionales (dominio, tiendas de apps) se deciden aparte.
- **Funciona en el súper.** La lista de la compra funciona sin cobertura.

## 2. Actores y roles

| Actor | Descripción | Puede |
|---|---|---|
| **Admin de plataforma** | El propietario de la instancia (Raúl) | Generar/revocar códigos de plataforma, ver lista de casas y usuarios (no su contenido), desactivar cuentas |
| **Owner de casa** | Quien crea la casa | Todo lo de admin de casa + transferir propiedad, borrar la casa, exportar datos |
| **Admin de casa** | Miembro con permisos de gestión | Invitar/expulsar miembros (no al owner), activar/desactivar módulos, editar datos de la casa |
| **Miembro** | Adulto con cuenta | Usar los módulos activos, editar su perfil en esa casa |

MVP: solo adultos con cuenta propia. Futuro (no implementar sin issue): perfiles sin login (niños, mascotas), invitados temporales, tablet compartida con selector "¿Quién eres?" + PIN.

## 3. Identidad: "quién es quién"

Dos niveles de perfil:
- **Global (`users`)**: nombre, email, avatar, fecha de nacimiento (opcional), alergias/intolerancias y "no me gusta" (opcionales, los usa `meals`).
- **Por casa (`memberships`)**: apodo en esa casa, relación (texto libre: "pareja", "mamá", "compi"), color (para pintar sus cosas en todos los módulos), rol.

Pantalla **"La casa"**: tarjetas de cada miembro (avatar, apodo, relación, color, rol) y sus estadísticas ligeras por módulo (tareas hechas este mes, balance de gastos).

## 4. Flujos núcleo (MVP)

1. **Alta con código de plataforma** → crear cuenta → crear casa (nombre, icono, zona horaria, moneda) → elegir módulos → invitar.
2. **Invitación a casa** → enlace o QR con token (caduca, nº de usos, rol) → si no tiene cuenta, la crea en ese momento (el token de casa también habilita el registro) → completa su perfil en esa casa.
3. **Selector de casa** (si pertenece a varias), recordando la última.
4. **Panel de la casa**: widgets de los módulos activos + feed de actividad reciente ("Lucía completó *Sacar la basura*").
5. **Ajustes de casa**: miembros, roles, invitaciones activas, módulos, exportar (JSON/CSV por módulo), borrar casa.
6. **Recuperar contraseña**: por email si hay SMTP configurado (Brevo/Resend tienen plan gratuito); si no, el admin de plataforma genera un enlace de reseteo de un solo uso.

## 5. Modelo de datos núcleo (PocketBase)

```
users (auth)        name, avatar, birthday?, allergies[] , dislikes[], platform_role(admin|user)
platform_invites    code_hash, created_by, expires_at, max_uses, uses, revoked
households          name, icon, timezone, currency, created_by
memberships         user, household, role(owner|admin|member), nickname, relation, color, joined_at   UNIQUE(user,household)
household_invites   household, token_hash, role, expires_at, max_uses, uses, created_by, revoked
household_modules   household, module_id, enabled, settings(json)                                   UNIQUE(household,module_id)
activity            household, actor, module_id, action, ref_collection, ref_id, summary, created
push_subscriptions  user, endpoint, p256dh, auth, user_agent, created
```

- Códigos y tokens se guardan **hasheados**; el valor en claro solo se muestra una vez al crearlo.
- API rule base para colecciones de módulo (adaptar sintaxis exacta de la versión de PocketBase y cubrir con tests):
  `@request.auth.id != "" && @collection.memberships.household ?= household && @collection.memberships.user ?= @request.auth.id`
  ⚠️ Verificar con tests que ambas condiciones se evalúan sobre **la misma** fila de memberships (si no, usar un campo de relación inverso o una regla vía `household.members`). Este es el punto de seguridad más crítico del proyecto.

## 6. Contrato de módulo

Backend (`server/internal/modules/<id>/`):
```go
type Module interface {
    ID() string
    Dependencies() []string            // p. ej. meals → ["shopping"]
    Register(app core.App) error       // migraciones, rutas bajo /api/m/<id>/..., hooks
}
```
Frontend (`web/src/modules/<id>/module.ts`):
```ts
export const module: HubModule = {
  id, name, icon, description,
  dependencies: [],
  routes,              // montadas bajo /h/:householdId/<id>
  Widget,              // tarjeta del panel (opcional)
  navOrder,
};
```
Documentación: `docs/modules/<id>.md` (qué hace, colecciones, reglas, rutas, decisiones). Activar un módulo con dependencias activa (o exige) sus dependencias.

---

## 7. Módulos del MVP

### 7.1 `shopping` — Lista de la compra
- Varias listas por casa (por defecto "Súper"). Ítem: nombre, cantidad, unidad, categoría/pasillo, nota, añadido por, marcado por/cuándo, origen (manual / receta X).
- Tiempo real (suscripciones de PocketBase) cuando hay conexión.
- **Offline-first**: lectura desde IndexedDB; cambios a una cola (outbox) con IDs generados en cliente → operaciones idempotentes; sincroniza al recuperar red. Conflictos: último en escribir gana por campo; "marcado" gana sobre "desmarcado" si ambos ocurrieron offline. Indicador visible de "pendiente de sincronizar".
- Autocompletado con el histórico de la casa; ordenación por categoría personalizable; "vaciar marcados".
- Widget: nº de pendientes + acceso rápido para añadir.

### 7.2 `chores` — Tareas del hogar
- Tarea: título, icono, recurrencia (una vez / cada N días / días de la semana / mensual), modo de asignación (fijo / rotación / cualquiera), puntos opcionales.
- Completar registra quién y cuándo; recalcula la siguiente fecha; en rotación avanza al siguiente miembro.
- Vistas: hoy, semana, por miembro (con su color). Historial y marcador de puntos del mes.
- Push: recordatorio de tareas de hoy (opt-in por usuario).

### 7.3 `expenses` — Gastos compartidos (tipo Splitwise)
- Gasto: descripción, importe (céntimos), moneda de la casa, pagado por, fecha, categoría, reparto (igual / importes exactos / porcentajes / partes) entre los miembros elegidos.
- Balances por miembro y **simplificación de deudas** ("Ana debe 23,40 € a Raúl"). Registrar liquidaciones.
- Resumen mensual por categoría y por miembro. Exportación CSV.
- Sin banca ni scraping. Reparto con resto asignado de forma determinista (documentado y testeado).

### 7.4 `meals` — Menú semanal y recetas (depende de `shopping`)
- Recetas: título, foto, raciones, tiempo, ingredientes estructurados (cantidad, unidad, nombre, texto original), pasos, etiquetas.
- **Importar desde URL**: el backend descarga (vía `safehttp`) y parsea `schema.org/Recipe` en JSON-LD. Si no hay JSON-LD, se ofrece edición manual con el texto prellenado (sin IA en el MVP).
- Plan semanal: huecos comida/cena por día con receta o texto libre y raciones.
- "Generar lista de la compra" para un rango de días: agrega ingredientes, escala raciones, permite desmarcar los que ya hay y los envía a `shopping` vía su servicio público.
- Aviso si una receta contiene alérgenos declarados por algún miembro (coincidencia por texto, sin promesas).

---

## 8. PWA, offline, push y nativo

- **PWA** desde el primer módulo: manifest, service worker (precache del shell), guía de instalación para iOS ("Compartir → Añadir a pantalla de inicio").
- **Push**: Web Push con VAPID (gratis), enviado desde Go (`github.com/SherClockHolmes/webpush-go` o equivalente, a justificar). En iOS solo funciona con la PWA instalada (iOS ≥ 16.4). Preferencias por usuario y por módulo.
- **Nativo (Capacitor)**: fase posterior. Costes a decidir por el propietario:
  - Android: APK instalable directamente **gratis**; Google Play: pago único (~25 $, verificar).
  - iOS: App Store y TestFlight requieren Apple Developer Program (~99 $/año, verificar). Sin él, en iPhone se usa la PWA.
  - En nativo, push vía FCM/APNs (`@capacitor/push-notifications`).

## 9. Hosting (gratis) — decisión abierta, el código debe ser portable

Necesario: HTTPS público (para que padres/amigos entren desde fuera y para push/PWA).

| Opción | Coste | Pros | Contras |
|---|---|---|---|
| **A. Mini-PC/portátil viejo/Raspberry en casa + Tailscale Funnel** | 0 € | URL HTTPS pública `*.ts.net` sin dominio ni abrir puertos; datos en casa | Depende de la luz/router de casa; hardware propio |
| **B. Casa + Cloudflare Tunnel** | 0 € + dominio (~10 €/año) | Muy robusto, dominio propio | Necesita dominio gestionado en Cloudflare |
| **C. Oracle Cloud "Always Free" (VM ARM)** | 0 € | 24/7, fuera de casa, recursos de sobra | Pide tarjeta para verificar; Oracle puede reclamar instancias inactivas (verificar política vigente) |

**Recomendación:** desarrollar en local; para la primera versión compartida, **A** (cero coste, cero dominio). Si se quiere independencia de casa, migrar a **C** — es la misma imagen Docker.
**Backups:** backup programado de PocketBase a almacenamiento S3 gratuito (Cloudflare R2 o Backblaze B2 tienen ~10 GB gratis, verificar) + prueba de restauración documentada en `deploy/RESTORE.md`.
**CI:** GitHub Actions (minutos gratuitos de repos privados son suficientes).

## 10. Roadmap (cada línea = issue/épica futura, no implementar sin issue `ready`)

Ideas de módulos y mejoras, para alimentar `/new-module`:
- `calendar` — agenda familiar con colores por miembro, cumpleaños automáticos, export ICS.
- `board` — tablón / nevera de post-its y avisos fijados.
- `home-manual` — "manual de la casa": garantías, facturas, revisiones (caldera, ITV), caducidades (DNI, pasaporte, seguros) con recordatorios, contactos útiles, wifi de invitados con QR.
- `pantry` — despensa con caducidades y "qué cocino con lo que tengo".
- `polls` — votaciones rápidas ("¿qué cenamos?", ruleta).
- `pets` / `plants` — paseos, veterinario, riegos.
- Perfiles sin login (niños, mascotas) y modo tablet compartida con PIN.
- Invitados temporales (canguro) con caducidad y vista reducida.
- Captura rápida en lenguaje natural ("compra leche y el martes dentista") — requiere API de IA (coste) → decisión.
- Chatbot / servidor MCP para operar la casa desde Claude — requiere endpoint público y modelo de permisos.
- Precios de supermercado (tickets propios / entrada manual primero; scraping desaconsejado) — ver riesgos en el plan v2.
- Integración bancaria (Enable Banking / CSV) — fuera de alcance salvo decisión expresa.

## 11. Decisiones abiertas (preguntar al propietario cuando bloqueen)

1. Nombre del producto e icono.
2. Hosting definitivo (A/B/C) y si se compra dominio.
3. ¿Pagar Apple Developer / Google Play, o quedarse en PWA + APK?
4. ¿SMTP gratuito para emails (recuperar contraseña, invitaciones) o solo enlaces manuales?
5. ¿Login con Google además de email/contraseña?
6. Multi-idioma (por ahora solo español; textos centralizados por módulo para no cerrar la puerta).
