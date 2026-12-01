import { Avatar } from '../../ui/Avatar'
import type { Occurrence } from './api'
import { colorHex } from './editor'
import { timeRange, untilLabel } from './labels'
import type { PersonChip } from './hooks'
import { ageLabel } from './offline'

/** Event colour (decorative: the colour name is written where it matters). */
export function ColorDot({ color, className = 'size-3' }: { color: string; className?: string }) {
  return <span aria-hidden="true" className={`inline-block shrink-0 rounded-full ${className}`} style={{ backgroundColor: colorHex(color) }} />
}

type RowProps = { occurrence: Occurrence; day: string; timeZone: string; onOpen: (o: Occurrence) => void }

/** An occurrence on a day: colour, title, when, place; opens the detail. */
export function OccurrenceRow({ occurrence: o, day, timeZone, onOpen }: RowProps) {
  const until = untilLabel(o, day, timeZone)
  return (
    <li>
      <button
        type="button"
        onClick={() => onOpen(o)}
        className="flex min-h-14 w-full items-start gap-3 rounded-2xl border border-slate-200 bg-white p-3 text-left outline-none focus-visible:ring-2 focus-visible:ring-brand-600 active:bg-slate-50"
      >
        <ColorDot color={o.color} className="mt-1.5 size-3" />
        <span className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className="break-words font-semibold text-slate-900">{o.title}</span>
          <span className="text-sm text-slate-700">{timeRange(o, timeZone)}</span>
          {until && <span className="text-sm text-slate-600">{until}</span>}
          {o.location && <span className="break-words text-sm text-slate-600">{o.location}</span>}
        </span>
        {o.recurring && (
          <span className="shrink-0 text-slate-500">
            <span aria-hidden="true">🔁</span>
            <span className="sr-only">Se repite</span>
          </span>
        )}
      </button>
    </li>
  )
}

/** Who: "Tú", names with avatar, "Antiguo miembro"; nobody → "Toda la casa". */
export function PeopleList({ people }: { people: PersonChip[] }) {
  if (!people.length) return <p className="text-slate-800">Toda la casa</p>
  return (
    <ul aria-label="Quién" className="flex flex-wrap gap-2">
      {people.map((p) => (
        <li key={p.id} className="flex min-h-8 items-center gap-1.5 rounded-full bg-slate-100 py-1 pl-1 pr-3 text-sm text-slate-800">
          <Avatar name={p.avatarName} color={p.color} size="sm" />
          <span>{p.name}</span>
        </li>
      ))}
    </ul>
  )
}

/** Without network: what is shown is a copy (its age) and nothing can be changed. */
export function ReadOnlyNotice({ savedAt }: { savedAt: number }) {
  return (
    <div role="status" className="rounded-2xl border border-slate-300 bg-slate-100 p-3 text-sm text-slate-800">
      <p className="font-semibold">Sin conexión · solo lectura</p>
      <p>{`${ageLabel(savedAt)}. Para crear, editar o borrar necesitas conexión.`}</p>
    </div>
  )
}
