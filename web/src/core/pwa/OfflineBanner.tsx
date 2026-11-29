import { useOnline } from './online'

/** Strip at the top while the device has no network; pages show their own "Sin conexión" + Reintentar. */
export function OfflineBanner() {
  const online = useOnline()
  if (online) return null
  return (
    <div role="status" aria-label="Sin conexión" className="bg-slate-800 px-4 py-2 pt-[calc(0.5rem+env(safe-area-inset-top))] text-center text-sm text-white">
      <strong>Sin conexión.</strong> Lo que necesite el servidor se cargará cuando vuelvas a tener red.
    </div>
  )
}
