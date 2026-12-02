import { formatDateTime, toIsoUtc, useHousehold, usePerson } from '../contract'
import { formatQuantity, type Item } from './model'

type Props = { householdId: string; item: Item; onToggle: (item: Item) => void; onEdit: (item: Item) => void }

/** One product: checkbox (≥ 44 px, named "Marcar …"), name, quantity, note, who added or checked it and pending state. */
export function ItemRow({ householdId, item, onToggle, onEdit }: Props) {
  const person = usePerson(householdId)
  const timeZone = useHousehold(householdId)?.timezone || 'UTC'
  const quantity = formatQuantity(item.quantity, item.unit)
  return (
    <li className="flex min-h-14 items-center gap-1 rounded-2xl border border-slate-200 bg-white pr-1">
      <label className="flex size-12 shrink-0 cursor-pointer items-center justify-center rounded-2xl has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-brand-600">
        <input
          type="checkbox"
          checked={item.checked}
          onChange={() => onToggle(item)}
          aria-label={`Marcar ${item.name}`}
          className="size-6 accent-brand-600"
        />
      </label>
      <div className="flex min-w-0 flex-1 flex-col py-2">
        <p className={`break-words ${item.checked ? 'text-slate-500 line-through' : 'font-medium text-slate-900'}`}>
          {item.name}
          {quantity && <span className="font-normal text-slate-600"> · {quantity}</span>}
        </p>
        {item.note && <p className="break-words text-sm text-slate-600">{item.note}</p>}
        {!item.checked && item.added_by && (
          <p className="text-sm text-slate-600">{`Añadido por ${person(item.added_by).name}`}</p>
        )}
        {item.checked && item.checked_at && (
          <p className="text-sm text-slate-600">
            {`Marcado por ${person(item.checked_by).name} · `}
            <time dateTime={toIsoUtc(item.checked_at)}>{formatDateTime(item.checked_at, timeZone)}</time>
          </p>
        )}
        {!!item.pending && (
          <p className="inline-flex items-center gap-1 text-xs font-semibold text-amber-900">
            <span aria-hidden="true">⏳</span> Sin enviar
          </p>
        )}
      </div>
      <button
        type="button"
        onClick={() => onEdit(item)}
        aria-label={`Editar ${item.name}`}
        className="flex size-11 shrink-0 items-center justify-center rounded-full text-lg text-slate-600 outline-none focus-visible:ring-2 focus-visible:ring-brand-600 active:bg-slate-100"
      >
        <span aria-hidden="true">✏️</span>
      </button>
    </li>
  )
}
