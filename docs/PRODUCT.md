# Hub Familiar — especificación de producto

Versión 1 · 28/11/2026. Sustituye al "plan técnico v2" (enfoque híbrido Mealie + Actual + PocketBase), que se descartó porque cada app de terceros trae su propio modelo de usuarios y de "hogar", y el centro de este producto es justo eso: **una identidad, varias casas, apps dentro de cada casa**. De aquel plan se conservan: PocketBase, la prudencia con scraping y banca, el MCP como idea futura y la disciplina de backups.

---

## 1. Visión

> "Creo la casa de mis padres, les añado por su email y les paso el enlace: entran con un código que les llega al correo y ya ven su casa. Yo tengo la mía con mi pareja. A unos amigos les paso un código y ellos crean la suya. Dentro, cada uno sabe quién es quién y usamos las herramientas que nos sirvan."

Principios:
- **Privado y por invitación.** No es un SaaS abierto: solo el administrador de la plataforma crea casas o reparte códigos para crearlas. Nadie se registra por su cuenta.
- **Casas aisladas.** Lo de una casa nunca se ve desde otra.
- **Modular.** Cada herramienta es un módulo activable por casa. Se proponen nuevas herramientas mediante issues (`/new-module`).
- **Gratis de operar.** Infraestructura 0 €; los costes opcionales (dominio, tiendas de apps) se deciden aparte.
- **Funciona en el súper.** La lista de la compra funciona sin cobertura.

## 2. Actores y roles

| Actor | Descripción | Puede |
|---|---|---|
| **Admin de plataforma** | El propietario de la instancia (Raúl) | Crear casas, añadir/quitar miembros por email en **cualquier** casa, activar módulos, nombrar owner, generar/revocar códigos de creación de casa, ver lista de casas y usuarios (**no su contenido**: solo ve datos de una casa si es miembro), desactivar cuentas, generar enlaces de acceso de emergencia |
| **Owner de casa** | Quien creó la casa con un código, o a quien el admin nombra | Añadir/quitar miembros por email en **su** casa, activar/desactivar módulos, editar datos de la casa, exportar |
| **Miembro** | Adulto con cuenta | Usar los módulos activos, editar su perfil en esa casa |

Una casa puede no tener owner (la gestiona solo el admin de plataforma). Borrar una casa y transferir la propiedad: solo el admin de plataforma en el MVP.

MVP: solo adultos con cuenta propia. Futuro (no implementar sin issue): perfiles sin login (niños, mascotas), invitados temporales, tablet compartida con selector "¿Quién eres?" + PIN, roles de gestión más finos dentro de una casa.

## 3. Identidad: "quién es quién"

Dos niveles de perfil:
- **Global (`users`)**: nombre, email, avatar, fecha de nacimiento (opcional), alergias/intolerancias y "no me gusta" (opcionales, los usa `meals`).
- **Por casa (`memberships`)**: apodo en esa casa, relación (texto libre: "pareja", "mamá", "compi"), color (para pintar sus cosas en todos los módulos), rol.

Pantalla **"La casa"**: tarjetas de cada miembro (avatar, apodo, relación, color, rol) y sus estadísticas ligeras por módulo (tareas hechas este mes, gastos apuntados este mes).

## 4. Flujos núcleo (MVP)

**Acceso sin contraseñas:** se entra con el email y un **código de 6 dígitos que llega al correo** (OTP). La sesión dura semanas y se renueva al abrir la app, así que el código se pide pocas veces. Solo pueden entrar emails que ya tengan cuenta; las cuentas solo las crea el sistema en los flujos 1 y 2.

1. **Camino A — el admin crea la casa:** el admin crea la casa (nombre, icono, zona horaria, moneda) → añade miembros por email (y nombre) → cada uno recibe un email de bienvenida con el enlace de la app (el admin también puede copiarlo y mandarlo por WhatsApp) → abre el enlace, escribe su email, recibe el código y entra directamente en su casa → completa su perfil en esa casa.
2. **Camino B — código de creación de casa:** el admin genera un código (un solo uso, caduca) y lo pasa como enlace `/join#<código>` → la persona escribe su nombre, su email y los datos de su casa → se crea su cuenta (si no existía) y la casa, con ella como **owner** → recibe el código por correo y entra → añade a sus miembros por email como en el camino A.
3. **Añadir a alguien que ya tiene cuenta** (en otra casa): se añade su email y la casa le aparece sin más.
4. **Selector de casa** (si pertenece a varias), recordando la última.
5. **Panel de la casa**: widgets de los módulos activos + feed de actividad reciente ("Lucía completó *Sacar la basura*").
6. **Ajustes de casa** (admin de plataforma u owner): miembros, módulos, datos de la casa, exportar (JSON/CSV por módulo).
7. **Panel de admin de plataforma**: casas, usuarios, códigos de creación de casa, enlace de acceso de emergencia.
8. **Si el correo no llega** (spam, error del proveedor): el admin de plataforma genera un **enlace de acceso** de un solo uso que caduca en 24 h y lo manda por WhatsApp.

## 5. Modelo de datos núcleo (PocketBase)

```
users (auth)        name, avatar, birthday?, allergies[] , dislikes[], platform_role(admin|user)
household_codes     code_hash, created_by, expires_at, used_by?, used_at?, household?, revoked     (camino B, un solo uso)
households          name, icon, timezone, currency, created_by
memberships         user, household, role(owner|member), nickname, relation, color, added_by, joined_at   UNIQUE(user,household)
access_links        user, token_hash, created_by, expires_at, used_at?                          (enlace de emergencia)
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
Construido en E4 (#6); detalle en [`modules/shopping.md`](modules/shopping.md).
- Varias listas por casa: siempre existe "Súper" (se renombra, no se borra) y se pueden crear más (Farmacia, Bricolaje…); borrar una lista borra sus productos tras confirmar. Cualquier miembro puede hacerlo todo.
- Producto: nombre, cantidad y unidad opcionales (cantidad con decimales; unidad con sugerencias o texto libre), categoría de una lista fija de 10 que cada casa ordena como su súper, nota, añadido por, marcado por y cuándo (hora de la casa), origen (manual o receta).
- Tiempo real (suscripciones de PocketBase) cuando hay conexión: lo que hace un miembro aparece en segundos en los demás.
- **Offline-first**: lectura desde IndexedDB; cambios a una cola (outbox) con ids generados en el cliente → operaciones idempotentes, sin duplicados; se sincroniza al recuperar la red. Conflictos: último en escribir gana por campo; "marcado" gana sobre "desmarcado" no visto; un borrado gana sobre una edición y quien editaba ve "Ana borró «leche»". Indicador visible de "pendiente de sincronizar". La app debe abrirse con conexión; después se usa sin red.
- Autocompletado con el histórico de la casa (sobrevive a "vaciar marcados"; se puede olvidar una sugerencia), la categoría de cada producto se recuerda, aviso "Ya está en la lista" sin fusionar, "vaciar marcados".
- Cerrar sesión con cambios sin enviar pide confirmación; al cerrar se borran las listas del dispositivo.
- Actividad solo con resúmenes (lista creada o borrada, marcados vaciados, productos añadidos desde una receta), nunca por producto.
- Widget: pendientes de "Súper" + añadir rápido, también sin conexión.
- Para otros módulos (`meals`): `shopping.Service` añade productos desde una receta.

### 7.2 `chores` — Tareas de la casa (repetitivas, por turnos)
Construido en E5 (#7); detalle en [`modules/chores.md`](modules/chores.md).
- Para que las tareas que se repiten no dependan de la memoria de nadie: qué toca hoy y esta semana, a quién le toca y quién hizo qué. **Sin puntos ni marcador**: no es una competición.
- Tarea: título, icono opcional y repetición: cada N días (contando desde el día en que se hace), ciertos días de la semana o un día al mes (si el mes no lo tiene, el último). No hay tareas sueltas «de una vez». Primera vez: hoy por defecto.
- A quién le toca: una persona fija, por turnos entre las personas elegidas (en el orden elegido) o cualquiera. Quien sale de la casa sale de los turnos; sin nadie, pasa a «Cualquiera».
- «Hecho» anota quién y cuándo, calcula la siguiente vez y, por turnos, pasa a la siguiente persona después de a quien le tocaba (aunque la haga otro). «Saltar» cuenta la vez sin cambiar el turno; «Posponer» la mueve (como mucho hasta la vez siguiente). Las atrasadas no se acumulan: una sola vez pendiente por tarea. «Deshacer» la última marca devuelve fecha y turno.
- Vistas: Hoy (atrasadas arriba), Semana y Por persona (con su color y nombre); todas las tareas (editar, pausar, borrar) e historial por mes, para siempre. Cualquier miembro lo hace todo.
- Días en la zona horaria de la casa. Widget: las de hoy, primero las tuyas, con «Hecho» directo. Actividad: un evento al crear una tarea, sin título.
- Fuera de alcance: puntos y marcador, tareas de una vez, modo sin conexión, subtareas, fotos y estadísticas. Los recordatorios push de las tareas de hoy llegan con E8 (`chores.DueToday`).

### 7.3 `expenses` — Gastos de la casa (registro e informe)
Construido en E6 (#8); detalle en [`modules/expenses.md`](modules/expenses.md).
- Para saber **en qué se va el dinero de la casa**, no para saldar cuentas: no hay repartos, balances, deudas ni liquidaciones; nadie le debe nada a nadie.
- Gasto: importe (céntimos enteros, moneda de la casa, sin conversiones), descripción, categoría, fecha (día en la zona horaria de la casa) y «pagado por» opcional e informativo (por defecto quien lo apunta; se puede dejar «Sin indicar»). Se guarda quién lo apuntó y quién lo editó por última vez. Cualquier miembro añade, edita y borra cualquier gasto.
- Categorías con icono (diez por defecto, de Supermercado a «Otros»); cualquier miembro las crea, renombra, ordena y borra. Al borrar una, sus gastos pasan a otra («Otros» por defecto): nunca se borran gastos. «Otros» no se borra.
- Lista del mes agrupada por día, con su total y filtros por categoría y por quién pagó.
- Informe del mes (total, comparación con el mes anterior, por categoría y por persona) y del año (los 12 meses y por categoría). Exportación CSV del mes o del año para hojas de cálculo en español.
- Widget: gastado este mes, categoría con más gasto y «Añadir gasto». Actividad: un evento al añadir un gasto, sin importe ni descripción.
- Fuera de alcance: ingresos, presupuestos, gastos recurrentes, modo sin conexión, push, tickets o fotos, banca o scraping y varias monedas en una casa.

### 7.4 `meals` — Menú semanal y recetas (depende de `shopping`)
- Recetas: título, raciones, tiempo, ingredientes (línea de texto que el servidor lee en cantidad, unidad y nombre, corregible a mano), pasos, etiquetas y un enlace de origen opcional (solo texto, nunca se descarga). **Sin fotos ni importación desde una web** (decisión del propietario, 30/11/2026).
- Menú semanal: comida y cena de cada día (hasta 4 platos por hueco) con una receta y sus raciones, o texto libre («Sobras»); «Copiar semana anterior» rellena solo los huecos vacíos.
- «Mandar a la compra» para un periodo de 1 a 14 días: junta ingredientes, escala por raciones, permite desmarcar lo que ya hay (lo pendiente en la lista sale como «Ya en la lista») y lo envía a `shopping` vía su servicio público.
- Widget «Hoy se come» en el panel. Sin modo sin conexión. **Sin aviso de alérgenos.**
- Detalle y decisiones: `docs/modules/meals.md`.

### 7.5 `calendar` — Calendario de la casa
Construido en #131; detalle en [`modules/calendar.md`](modules/calendar.md).
- Un sitio común para los planes de la casa (médico, cumpleaños, viajes, colegio, cenas): todos los eventos son de toda la casa y cualquier miembro crea, edita y borra cualquiera. Sin eventos privados.
- Evento: título, todo el día o inicio–fin (varios días = viaje, máx. 31), repetición (cada día, semana, mes o año, con «hasta» opcional; 29–31 → último día del mes, 29-feb → 28-feb), quién va (nadie = toda la casa; quien sale de la casa queda como «Antiguo miembro»), lugar, notas, color de una paleta de 8 y recordatorio (solo se guarda; se enviará con E8). Los cumpleaños se crean a mano como eventos anuales.
- Repetición como serie + excepciones calculada en el servidor en la zona horaria de la casa (la hora local se mantiene tras el cambio de hora); en una serie, editar o borrar «Solo este día» o «Todos los días» (también el pasado).
- Vistas Mes (puntos de color con texto accesible) y Agenda (próximos 60 días). Widget: lo que queda de hoy y mañana con «Añadir evento». Actividad: un evento al crear, sin título.
- Sin conexión con la app abierta: lo ya visto, en solo lectura («Datos de hace X»), con una copia en el dispositivo por usuario y casa que se borra al cerrar sesión.
- Fuera de alcance: push (E8), ICS/Google/Apple, cumpleaños automáticos desde el perfil, «este y los siguientes», comentarios, asistencia, adjuntos y varios calendarios por casa.

### 7.6 `assistant` — Asistente (IA local)
Épica #157; detalle en [`modules/assistant.md`](modules/assistant.md).
- Captura rápida en lenguaje natural («compra leche, el martes dentista a las 17 y que Luis saque la basura los jueves») → tarjetas propuestas para la compra, el calendario y las tareas (solo los módulos activos en la casa), que la persona corrige y guarda con «Guardar todo» (todo o nada). Nada se guarda ni se registra antes de confirmar; el texto nunca va a logs.
- **Modelo abierto local** en la propia VM (Qwen3-4B, Apache 2.0, con llama.cpp): 0 €, sin API externa y sin que el texto salga de la máquina. Las fechas, horas y personas las resuelve el servidor, no el modelo.
- Motor opcional, apagado por defecto: lo enciende el propietario en la VM (`deploy/README.md`, guía I); apagado, el asistente sale «no disponible» y nada más cambia. Una propuesta a la vez y límite de uso por persona y casa.

---

## 8. PWA, offline, push y nativo

- **PWA** desde el primer módulo: manifest, service worker (precache del shell), guía de instalación para iOS ("Compartir → Añadir a pantalla de inicio").
- **Push** (hecho, E8): Web Push con VAPID enviado desde Go (`webpush-go`). Avisos de evento nuevo, recordatorios del calendario, tareas de hoy y compra agrupada (este último apagado por defecto). Cada persona los activa por dispositivo en «Mi perfil → Avisos» y elige qué tipos quiere. En iOS solo funciona con la PWA instalada (iOS ≥ 16.4). Sin horas de silencio por ahora.
- **Nativo (Capacitor)**: fase posterior. Costes a decidir por el propietario:
  - Android: APK instalable directamente **gratis**; Google Play: pago único (~25 $, verificar).
  - iOS: App Store y TestFlight requieren Apple Developer Program (~99 $/año, verificar). Sin él, en iPhone se usa la PWA.
  - En nativo, push vía FCM/APNs (`@capacitor/push-notifications`).

## 9. Hosting (gratis) — decidido: Oracle Cloud; el código sigue siendo portable

Necesario: HTTPS público (para que padres/amigos entren desde fuera y para push/PWA).

| Opción | Coste | Pros | Contras |
|---|---|---|---|
| **A. Mini-PC/portátil viejo/Raspberry en casa + Tailscale Funnel** | 0 € | URL HTTPS pública `*.ts.net` sin dominio ni abrir puertos; datos en casa | Depende de la luz/router de casa; hardware propio |
| **B. Casa + Cloudflare Tunnel** | 0 € + dominio (~10 €/año) | Muy robusto, dominio propio | Necesita dominio gestionado en Cloudflare |
| **C. Oracle Cloud "Always Free" (VM ARM)** | 0 € | 24/7, fuera de casa, recursos de sobra | Pide tarjeta para verificar; Oracle puede reclamar instancias inactivas (verificar política vigente) |

**Decisión (29/11/2026):** **C**, Oracle Cloud "Always Free" (VM ARM), sin PC en casa y sin dominio: la dirección es `https://<máquina>.<tailnet>.ts.net` con Tailscale Funnel. La cuenta se queda de momento en el nivel gratuito; pasarla a "Pay As You Go" (sigue gratis dentro de los límites y evita que Oracle reclame la VM por poco uso) se decide antes de publicar, junto con el nombre de la dirección. **Plan B:** un VPS pequeño de pago (~4–5 €/mes) con la misma imagen, el mismo compose y la copia del bucket. Guía: `deploy/README.md`.
**Backups:** copia diaria de madrugada (hora de Madrid) a Backblaze B2 (10 GB gratis, sin tarjeta), se guardan las 14 últimas; aviso si una copia falla (Healthchecks.io) o si la app cae (UptimeRobot). Restauración ensayada en `deploy/RESTORE.md`.
**Versiones:** cuando el propietario dice "publica", se crea una versión y GitHub publica la imagen (gratis por ser repo público); la VM la instala sola por la noche, después de la copia.
**CI:** GitHub Actions (minutos gratuitos).

## 10. Roadmap (cada línea = issue/épica futura, no implementar sin issue `ready`)

Ideas de módulos y mejoras, para alimentar `/new-module`:
- `calendar` v2 — cumpleaños automáticos desde el perfil, export ICS, «este y los siguientes» (v1 construido, §7.5).
- `board` — tablón / nevera de post-its y avisos fijados.
- `home-manual` — "manual de la casa": garantías, facturas, revisiones (caldera, ITV), caducidades (DNI, pasaporte, seguros) con recordatorios, contactos útiles, wifi de invitados con QR.
- `pantry` — despensa con caducidades y "qué cocino con lo que tengo".
- `polls` — votaciones rápidas ("¿qué cenamos?", ruleta).
- `pets` / `plants` — paseos, veterinario, riegos.
- Perfiles sin login (niños, mascotas) y modo tablet compartida con PIN.
- Invitados temporales (canguro) con caducidad y vista reducida.
- Asistente v2 (con el modelo local de §7.6): «¿qué cenamos?», receta pegada → receta, resumen del domingo.
- Chatbot / servidor MCP para operar la casa desde Claude — requiere endpoint público y modelo de permisos.
- Precios de supermercado (tickets propios / entrada manual primero; scraping desaconsejado) — ver riesgos en el plan v2.
- Integración bancaria (Enable Banking / CSV) — fuera de alcance salvo decisión expresa.

## 11. Decisiones abiertas (preguntar al propietario cuando bloqueen)

1. Nombre del producto e icono.
2. ~~Hosting definitivo (A/B/C) y si se compra dominio.~~ **Decidido (29/11/2026): Oracle Cloud gratis (C) sin dominio, plan B en VPS** (§9). Pendiente antes de publicar en Oracle: nombre de la dirección y pasar o no la cuenta a "Pay As You Go".
3. ¿Pagar Apple Developer / Google Play, o quedarse en PWA + APK?
4. ~~¿SMTP o solo enlaces manuales?~~ **Decidido (28/11/2026): SMTP desde el principio** (login con código por email). Pendiente: proveedor (Brevo, plan gratuito) y remitente; sin dominio propio los correos pueden caer en spam → valorar dominio (~10 €/año) si pasa.
5. ¿Login con Google además de email/contraseña?
6. Multi-idioma (por ahora solo español; textos centralizados por módulo para no cerrar la puerta).
