# home-hub · Hub Familiar

Plataforma familiar privada, solo por invitación: cada grupo crea su **casa**, invita a sus miembros y activa **módulos** (lista de la compra, tareas, gastos compartidos, menú y recetas…). PWA instalable y, más adelante, app nativa con Capacitor.

- Producto: [`docs/PRODUCT.md`](docs/PRODUCT.md)
- Arquitectura y plan de implementación: [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md)
- Flujo de trabajo por issues: [`docs/WORKFLOW.md`](docs/WORKFLOW.md)

## Requisitos
Go ≥ 1.23 · Node ≥ 22 · Docker (opcional)

## Uso
```powershell
copy .env.example .env
npm install
npm run dev        # backend + web en paralelo
npm run validate   # gate completo (lo mismo que la CI)
```

### Correos en local (códigos de acceso)
El login es con código por email. En desarrollo, `npm run mail` arranca Mailpit (sin Docker; con Docker: `docker compose -f deploy/compose.dev.yaml up -d`) en SMTP `localhost:1025`. En `.env` pon `SMTP_HOST=localhost`, `SMTP_PORT=1025`, `SMTP_SENDER=hub@example.com` (y `HUB_ADMIN_EMAIL` para tener el primer admin) y abre http://localhost:8025 para ver los códigos. `npm run dev` carga `.env` automáticamente; las variables que ya existan en el entorno tienen prioridad.
