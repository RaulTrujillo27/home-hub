import { useId, type ReactNode } from 'react'
import { Field, Select } from '../../ui/form'
import { CATEGORIES, MAX_NOTE, MAX_UNIT, UNIT_SUGGESTIONS, type Category, type ItemDraft } from './model'

type Props = {
  draft: Pick<ItemDraft, 'quantity' | 'unit' | 'category' | 'note'>
  onChange: (patch: Partial<ItemDraft>) => void
  /** Extra field between the category and the note (e.g. the list). */
  afterCategory?: ReactNode
}

/** Quantity, unit, category and note: shared by "add product" and the edit sheet. */
export function ItemDetailFields({ draft, onChange, afterCategory }: Props) {
  const unitsId = useId()
  const noteId = useId()
  return (
    <>
      <div className="grid grid-cols-2 gap-3">
        <Field label="Cantidad" inputMode="decimal" placeholder="1,5" value={draft.quantity} onChange={(e) => onChange({ quantity: e.target.value })} />
        <Field label="Unidad" list={unitsId} placeholder="kg, ud…" value={draft.unit} onChange={(e) => onChange({ unit: e.target.value })} maxLength={MAX_UNIT} />
        <datalist id={unitsId}>
          {UNIT_SUGGESTIONS.map((u) => <option key={u} value={u} />)}
        </datalist>
      </div>
      <Select label="Categoría" value={draft.category} onChange={(e) => onChange({ category: e.target.value as Category | '' })}>
        <option value="">Sin categoría</option>
        {CATEGORIES.map(([value, label]) => <option key={value} value={value}>{label}</option>)}
      </Select>
      {afterCategory}
      <div className="flex flex-col gap-1.5">
        <label htmlFor={noteId} className="font-medium text-slate-800">Nota</label>
        <textarea
          id={noteId}
          value={draft.note}
          onChange={(e) => onChange({ note: e.target.value })}
          maxLength={MAX_NOTE}
          rows={2}
          className="min-h-11 rounded-xl border border-slate-300 bg-white p-3 text-base outline-none focus-visible:ring-2 focus-visible:ring-brand-600"
        />
      </div>
    </>
  )
}
