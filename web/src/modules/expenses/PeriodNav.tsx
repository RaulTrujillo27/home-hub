import { Button } from '../../ui/Button'

type Props = { label: string; unit: 'Mes' | 'Año'; onPrevious: () => void; onNext: () => void }

/** "‹ noviembre de 2026 ›": the shown period as a heading between previous/next buttons. */
export function PeriodNav({ label, unit, onPrevious, onNext }: Props) {
  return (
    <div className="flex items-center justify-between gap-2">
      <Button variant="ghost" className="min-w-11 px-3" onClick={onPrevious} aria-label={`${unit} anterior`}>
        <span aria-hidden="true">‹</span>
      </Button>
      <h2 className="text-center text-lg font-semibold first-letter:uppercase" aria-live="polite">{label}</h2>
      <Button variant="ghost" className="min-w-11 px-3" onClick={onNext} aria-label={`${unit} siguiente`}>
        <span aria-hidden="true">›</span>
      </Button>
    </div>
  )
}
