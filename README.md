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
