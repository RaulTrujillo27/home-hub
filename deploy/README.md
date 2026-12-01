# Despliegue de Hub Familiar

Guía para poner la app en Internet y mantenerla. Producción: una **VM gratuita de Oracle Cloud** (ARM) con Docker; la dirección pública es `https://<máquina>.<tailnet>.ts.net` gracias a **Tailscale Funnel** (HTTPS sin dominio y sin abrir puertos). Plan B: cualquier VPS pequeño con el mismo `compose.yaml` y la copia de seguridad.

> Regla para todas las guías: **nunca pegues claves ni contraseñas en el chat ni en el repo.** Claude te deja en tu PC una plantilla fuera del repo; tú pegas ahí cada clave y Claude la copia a la VM sin mostrarla. Los precios y límites gratuitos se comprueban el día que se haga cada paso.

## Cómo encaja todo

```mermaid
graph LR
  M["Móvil (datos o wifi)"] -->|"HTTPS *.ts.net"| F["Tailscale Funnel"]
  F --> T["contenedor tailscale"]
  T -->|"http://hub:8090"| H["contenedor hub (PocketBase + web)"]
  H --> D[("volumen pb_data")]
  H -->|"copia diaria"| B[("Backblaze B2")]
  H -->|"latido"| HC["Healthchecks.io"]
  U["UptimeRobot"] -->|"cada 5 min"| F
  G["GitHub: tag vX.Y.Z"] -->|"imagen arm64/amd64"| R["ghcr.io"]
  R -->|"cada noche, tras la copia"| H
```

| Fichero | Para qué |
|---|---|
| `Dockerfile` | Imagen multi-arquitectura (`linux/arm64` + `linux/amd64`), sin shell, usuario sin privilegios, web embebida y comprobación de salud con el propio binario. |
| `compose.yaml` | Producción: `hub` + `tailscale`. El hub solo publica `127.0.0.1:8090` (consola de la VM), nunca en la IP pública. |
| `tailscale/serve.json` | Funnel declarado en fichero: HTTPS 443 → `http://hub:8090`. |
| `tailscale.env.example` | Plantilla de `/opt/hub/tailscale.env` con `TS_AUTHKEY`: solo la lee el contenedor `tailscale` y se borra tras el primer arranque. |
| `cloud-init.yaml` | Script de inicialización de la VM (se pega al crearla). |
| `vm/` | `install.sh` (coloca todo en `/opt/hub`), servicio `hub`, temporizador y `update.sh`. |
| `scripts/` | Comprobaciones que ejecuta la CI (compose e imagen). |
| `compose.dev.yaml` | Solo desarrollo (Mailpit). |

En la VM: `/opt/hub/{compose.yaml, .env, tailscale/serve.json, update.sh}` y una copia del repo en `/opt/hub-src`.

## Guías para el propietario (pasos manuales)

### A. Oracle Cloud (la VM), unos 30 min
1. Entra en oracle.com/cloud/free y pulsa "Start for free". La tarjeta solo sirve para verificar.
2. **Región de origen:** una cercana (por ejemplo Madrid o Fráncfort). No se puede cambiar después.
3. Con la cuenta activa: menú, Compute, Instances, Create instance.
4. Nombre `hub`. Imagen **Ubuntu 24.04**. Forma: "Change shape", Ampere, **VM.Standard.A1.Flex**, 2 OCPU y 12 GB (dentro de lo gratis).
5. En "Add SSH keys" elige "Paste public key" y pega la línea que te dará Claude (es la parte pública, no es secreta).
6. En "Advanced options", "Initialization script": pega el contenido de `deploy/cloud-init.yaml`.
7. Create. Si sale "Out of capacity", cambia de "Availability domain" o prueba más tarde (es habitual) y avisa a Claude.
8. Copia la "Public IP address" y dásela a Claude.

La cuenta se queda por ahora en el **nivel gratuito**. Oracle puede parar instancias gratuitas con muy poco uso; pasar a "Pay As You Go" con una alerta de presupuesto lo evita, pero es una **decisión pendiente** que se revisa al publicar en Oracle. Si se perdiera la VM, se recupera con el plan B (abajo) y la copia del bucket.

### B. Tailscale (la dirección https), unos 10 min
1. Entra en tailscale.com y crea la cuenta (con Google, Microsoft o GitHub). Plan Personal, gratis.
2. Admin console, DNS: activa **MagicDNS** y **HTTPS Certificates**.
3. Settings, Keys, "Generate auth key": **no reutilizable**, caducidad 90 días, sin etiquetas. Pégala en la plantilla de Tailscale (copia de `deploy/tailscale.env.example`, aparte de la del `.env`) como `TS_AUTHKEY`. (Claude conectará la propia VM al tailnet para el SSH privado con un enlace de inicio de sesión que tú abres.)
4. Mira el nombre de tu tailnet (Admin console, DNS; termina en `.ts.net`). La dirección será `https://<TS_HOSTNAME>.<tailnet>.ts.net` (`TS_HOSTNAME`, por defecto `hub`). Si quieres otro nombre de tailnet, cámbialo **antes** de dar la dirección a la familia: cambiarla después obliga a reinstalar la app en los móviles.
5. Funnel tiene que estar permitido en la política de acceso (Access controls). En tailnets nuevos ya viene (`nodeAttrs` con `"attr": ["funnel"]` para `autogroup:member`); si no, Claude te dirá qué añadir. Síntoma de que falta: el nombre `*.ts.net` existe en el DNS público pero sin dirección IP, aunque `tailscale funnel status` diga "Funnel on". Tras permitirlo, la dirección aparece en uno o dos minutos.

### C. Copias en Backblaze B2, unos 10 min
1. backblaze.com, B2 Cloud Storage, Sign up (no pide tarjeta para los 10 GB gratis).
2. Buckets, Create a Bucket: nombre único (por ejemplo `hub-backups-` y unas letras al azar), **Private**, cifrado activado.
3. En el bucket, Lifecycle Settings: **"Keep only the last version of the file"** (si no, los ficheros "borrados" siguen ocupando).
4. Application Keys, Add a New Application Key: acceso **solo a ese bucket**, "Read and Write". Copia a la plantilla `keyID` (`S3_ACCESS_KEY`), `applicationKey` (`S3_SECRET`, sale una sola vez), el nombre del bucket (`S3_BUCKET`) y el "Endpoint" del bucket (`S3_ENDPOINT=https://s3.<región>.backblazeb2.com`; la región, p. ej. `eu-central-003`, va en `S3_REGION`).

### D. Correo con una cuenta Gmail solo para la app, unos 10 min
1. Crea una cuenta Gmail nueva solo para la app (no tu correo personal).
2. Activa la verificación en dos pasos (Cuenta de Google, Seguridad).
3. Seguridad, "Contraseñas de aplicaciones": crea una llamada `hub` y pega los 16 caracteres en la plantilla (`SMTP_PASSWORD`). El resto: `SMTP_HOST=smtp.gmail.com`, `SMTP_PORT=465`, `SMTP_TLS=true`, `SMTP_USER=<la cuenta>`, `SMTP_SENDER="Hub Familiar <la cuenta>"`.

### E. Avisos, unos 10 min
1. uptimerobot.com, cuenta gratis, "New monitor" HTTP(s) con `https://<dirección>/api/health`, cada 5 min, aviso a tu email.
2. healthchecks.io, cuenta gratis, "Add check" llamado `backup`, periodo 1 día, margen 2 h. Copia la URL de "ping" a la plantilla (`HUB_BACKUP_PING_URL`). El hub la llama tras cada copia correcta y llama a `<url>/fail` si una copia falla, así el aviso llega en el momento.

### F. Publicar la imagen (una sola vez, tras la primera versión)
La primera vez que se publica una versión, GitHub crea el paquete `home-hub` como **privado**. En GitHub: tu perfil, Packages, `home-hub`, Package settings, "Change visibility", **Public**. Así la VM lo descarga sin contraseñas (es gratis por ser repo público). La imagen no contiene secretos (lo comprueba la CI).

Cuando termines A–F, dile a Claude "plantilla rellenada".

## G. Puesta en marcha (lo hace Claude por SSH)
1. cloud-init ya dejó Docker, Tailscale (sin conectar), actualizaciones automáticas de seguridad, el cortafuegos (solo SSH de entrada; Funnel es saliente), `/opt/hub`, el servicio `hub` y el temporizador `hub-update.timer`. Comprobar: `cloud-init status --wait` y `systemctl status hub-update.timer`.
2. Copiar la plantilla a `/opt/hub/.env` sin mostrarla (`scp` y `chmod 600`). Debe tener `HUB_PUBLIC_URL=https://<TS_HOSTNAME>.<tailnet>.ts.net`, `HUB_ADMIN_EMAIL`, `SMTP_*`, `S3_*` (`S3_ENDPOINT` con `https://`), `TS_HOSTNAME` y, si se usa, `HUB_BACKUP_PING_URL` (`https://`). Plantilla: `.env.example`. Copiar aparte la de Tailscale a `/opt/hub/tailscale.env` (también `chmod 600`): `TS_AUTHKEY` solo la recibe el contenedor `tailscale`, nunca el hub.
3. Si aún no se conoce el nombre del tailnet para `HUB_PUBLIC_URL`, arrancar antes solo Tailscale (`sudo docker compose -f /opt/hub/compose.yaml up -d --no-deps tailscale`) y leerlo en `tailscale status --json` (`DNSName`). Arrancar: `sudo systemctl start hub`. Comprobar `docker compose -f /opt/hub/compose.yaml ps` (los dos `healthy`). Si una variable está mal, el hub no arranca y el log dice cuál en español, sin mostrar su valor.
4. Crear el superusuario del panel técnico (solo por consola): `sudo docker compose -f /opt/hub/compose.yaml exec hub /app/hub superuser upsert <email> <contraseña-larga>`. El hub nunca imprime el enlace de instalación de PocketBase (llevaría un token en los logs): mientras no haya superusuario, solo escribe en el log este recordatorio, sin token.
5. Borrar `/opt/hub/tailscale.env` (`sudo rm`; ya no hace falta: el estado de Tailscale queda en su volumen y el compose arranca sin él).
6. Conectar la VM al tailnet para el SSH privado (`sudo tailscale up --ssh`) y, cuando funcione, cerrar el SSH público en la "Security List" de Oracle.
7. Probar en el móvil con datos (no wifi): abrir la dirección, entrar con código, instalar la PWA.

### H. Avisos push (claves VAPID)
1. Generar el par de claves en la VM, sin mostrarlo, y añadirlo a `.env` junto con `VAPID_SUBJECT` (`mailto:` + el email real del administrador; Apple rechaza los inventados):
   `sudo docker compose -f /opt/hub/compose.yaml run --rm --no-deps hub /app/hub vapid-keys | sudo tee -a /opt/hub/.env >/dev/null`
2. Copiar las dos claves al gestor de contraseñas (`sudo grep ^VAPID_ /opt/hub/.env`, en una terminal privada). Las tres variables van juntas: con una parcial el hub no arranca.
3. `sudo systemctl restart hub` y comprobar en «Mi perfil → Avisos» que se puede activar. `smoke-test.sh` falla si la clave privada aparece en los logs.
4. **Rotar las claves** invalida todas las suscripciones: los envíos devuelven error, el servidor las borra y cada persona tiene que volver a pulsar «Activar en este dispositivo». Solo rotar si la clave privada se ha filtrado.

## Operación diaria

Todos los comandos, en la VM y desde `/opt/hub` (`cd /opt/hub`):

| Qué | Comando |
|---|---|
| Estado | `docker compose ps` |
| Ver logs | `docker compose logs -f --tail 200 hub` (o `tailscale`) |
| Reiniciar | `sudo systemctl restart hub` |
| Actualizar ya | `sudo /opt/hub/update.sh --force` |
| Última actualización nocturna | `journalctl -u hub-update --since yesterday` |
| Versión en marcha | `docker inspect -f '{{ index .Config.Labels "org.opencontainers.image.version" }}' $(docker compose ps -q hub)` |
| Cambios en `deploy/` del repo | `sudo git -C /opt/hub-src pull && sudo sh /opt/hub-src/deploy/vm/install.sh` |

Los logs de Docker rotan solos (3 ficheros de 10 MB por contenedor).

### Panel técnico de PocketBase (`/_/`)
No está disponible en la dirección pública: el hub responde 404 a `/_/` y a la API de superusuarios cuando la petición llega por Funnel. Se entra:
- desde un dispositivo del tailnet (tu PC con Tailscale): la misma dirección `https://<máquina>.<tailnet>.ts.net/_/`;
- o con un túnel SSH: `ssh -L 8090:127.0.0.1:8090 <vm>` y abrir `http://localhost:8090/_/`.

Los ajustes de correo y de copias **no se cambian en el panel**: se leen siempre del `.env` y nunca se guardan en la base de datos.

### Copias de seguridad
- Copia automática diaria a las **01:30 UTC** (02:30 en invierno, 03:30 en verano, hora de Madrid) al bucket B2; se guardan las **14** últimas (`HUB_BACKUP_CRON`, `HUB_BACKUP_MAX_KEEP`).
- Tras cada copia correcta el hub avisa a Healthchecks.io y deja la marca `.hub_state/last_backup_ok` en el volumen de datos (la usa la actualización nocturna).
- Si una copia falla: aviso inmediato de Healthchecks.io (`/fail`) y error en `docker compose logs hub`, sin mostrar credenciales.
- Copia manual: desde el panel (`/_/`, sección Backups).
- Restaurar: `deploy/RESTORE.md` (fase 3, con ensayo real).

### Publicar una versión nueva
1. Tú dices "publica". Claude crea el tag `vX.Y.Z` en `main` y lo sube.
2. GitHub Actions (`.github/workflows/release.yml`) comprueba que el commit del tag está en `main` (si no, no publica nada), pasa el gate completo, prueba la imagen y la publica en `ghcr.io/raultrujillo27/home-hub` con las etiquetas `X.Y.Z` y `stable`.
3. Esa noche, a las **02:00 UTC** (30 min después de la copia), `hub-update.timer` descarga `stable` y la aplica **solo si hay una copia correcta de menos de 1 h**; si no, no actualiza y queda registrado (`journalctl -u hub-update`). Si la versión nueva no llega a `healthy`, el temporizador falla y UptimeRobot avisa.

La VM nunca compila: solo descarga la imagen.

**Protección de tags (una vez, la hace el propietario):** en GitHub, Settings, Rules, Rulesets, "New tag ruleset": objetivo `v*`, "Restrict creations", "Restrict updates" y "Restrict deletions", con bypass solo para ti. Así nadie más puede crear ni mover un tag de versión.

### Volver atrás
1. En `/opt/hub/.env`: `HUB_IMAGE_TAG=X.Y.Z` (la versión anterior) y `docker compose up -d`. Mientras esté fijada, la actualización nocturna no cambia de versión.
2. Si la versión nueva había cambiado la base de datos (migraciones), además hay que restaurar la copia de antes de actualizar (`deploy/RESTORE.md`): las migraciones solo avanzan.
3. Para volver a las actualizaciones automáticas: `HUB_IMAGE_TAG=stable`.

## Plan B: otro servidor
Cualquier VPS con Ubuntu 24.04 (arm64 o amd64, unos 4–5 €/mes): crear la VM con `cloud-init.yaml` (en un VPS sin el cortafuegos de Oracle activa `ufw` con solo SSH), copiar el `.env`, restaurar la última copia del bucket (`deploy/RESTORE.md`) y arrancar. Con el mismo `TS_HOSTNAME` (borrando antes la máquina vieja del tailnet) la dirección no cambia y las PWA instaladas siguen funcionando. Detalle y ensayo: fase 3 de la épica #5.

## Seguridad (resumen)
- Secretos solo en `/opt/hub/.env` (permisos 600, fuera del repo y de la imagen). `git grep` y la CI comprueban que la imagen no los contiene.
- El hub no tiene puertos en la IP pública; la VM solo acepta SSH de entrada (y, tras la puesta en marcha, solo por Tailscale).
- IP real del cliente: la IP más a la derecha de `X-Forwarded-For`, que pone Tailscale (`HUB_TRUSTED_PROXY_HEADER`); un cliente que falsifica la cabecera solo se limita a sí mismo.
- Panel y API de superusuarios: solo red privada o consola.
- Contenedor `hub`: sin shell, usuario sin privilegios, sistema de ficheros de solo lectura salvo `pb_data` y `/tmp`, sin capacidades.
