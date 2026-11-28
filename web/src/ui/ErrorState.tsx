import { Button } from './Button'

/** Inline expected error (offline, not allowed…) with an optional retry. */
export function ErrorState({ message, onRetry }: { message: string | null; onRetry?: () => void }) {
  return (
    <div role="alert" className="flex flex-col gap-3 rounded-2xl border border-red-200 bg-red-50 p-4">
      <p className="text-red-800">{message ?? 'No se ha podido cargar la información.'}</p>
      {onRetry && <Button variant="secondary" onClick={onRetry}>Reintentar</Button>}
    </div>
  )
}
