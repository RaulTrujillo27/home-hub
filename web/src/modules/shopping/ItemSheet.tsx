import { useId, useState, type FormEvent } from 'react'
import { Button } from '../../ui/Button'
import { Field, Select } from '../../ui/form'
import { Sheet } from '../../ui/Sheet'
import {
  CATEGORIES,
  draftFields,
  MAX_NOTE,
  MAX_UNIT,
  quantityInput,
  UNIT_SUGGESTIONS,
  validateDraft,
  type Category,
  type Item,
  type ItemDraft,
  type ItemFields,
  type ShoppingList,
} from './model'

type Props = {
  item: Item
  lists: ShoppingList[]
  onSave: (fields: ItemFields) => void
  onDelete: () => void
  onClose: () => void
}

/** Edit a product (name, quantity, unit, category, note, list) or delete it after confirming. Works offline. */
export function ItemSheet({ item, lists, onSave, onDelete, onClose }: Props) {
  const [confirming, setConfirming] = useState(false)
  return (
    <Sheet open onClose={onClose} title={confirming ? `¿Borrar «${item.name}»?` : 'Editar producto'}>
      {confirming ? (
        <>
          <p>Se quitará de la lista para toda la casa.</p>
          <div className="flex gap-2">
            <Button variant="danger" className="flex-1" onClick={onDelete}>Sí, borrar</Button>
            <Button variant="secondary" autoFocus onClick={() => setConfirming(false)}>Cancelar</Button>
          </div>
        </>
      ) : (
        <ItemForm item={item} lists={lists} onSave={onSave} onAskDelete={() => setConfirming(true)} onClose={onClose} />
      )}
    </Sheet>
  )
}

function ItemForm({ item, lists, onSave, onAskDelete, onClose }: Omit<Props, 'onDelete'> & { onAskDelete: () => void }) {
  const unitsId = useId()
  const noteId = useId()
  const [draft, setDraft] = useState<ItemDraft>({
    name: item.name,
    quantity: quantityInput(item.quantity),
    unit: item.unit,
    category: item.category,
    note: item.note,
    list: item.list,
  })
  const [error, setError] = useState<string | null>(null)
  const set = (patch: Partial<ItemDraft>) => setDraft((d) => ({ ...d, ...patch }))

  function submit(e: FormEvent) {
    e.preventDefault()
    const problem = validateDraft(draft)
    setError(problem)
    if (!problem) onSave(draftFields(draft))
  }

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <Field label="Nombre" value={draft.name} onChange={(e) => set({ name: e.target.value })} maxLength={100} required autoFocus />
      <div className="grid grid-cols-2 gap-3">
        <Field label="Cantidad" inputMode="decimal" placeholder="1,5" value={draft.quantity} onChange={(e) => set({ quantity: e.target.value })} />
        <Field label="Unidad" list={unitsId} placeholder="kg, ud…" value={draft.unit} onChange={(e) => set({ unit: e.target.value })} maxLength={MAX_UNIT} />
        <datalist id={unitsId}>
          {UNIT_SUGGESTIONS.map((u) => <option key={u} value={u} />)}
        </datalist>
      </div>
      <Select label="Categoría" value={draft.category} onChange={(e) => set({ category: e.target.value as Category | '' })}>
        <option value="">Sin categoría</option>
        {CATEGORIES.map(([value, label]) => <option key={value} value={value}>{label}</option>)}
      </Select>
      {lists.length > 1 && (
        <Select label="Lista" value={draft.list} onChange={(e) => set({ list: e.target.value })}>
          {lists.map((l) => <option key={l.id} value={l.id}>{l.name}</option>)}
        </Select>
      )}
      <div className="flex flex-col gap-1.5">
        <label htmlFor={noteId} className="font-medium text-slate-800">Nota</label>
        <textarea
          id={noteId}
          value={draft.note}
          onChange={(e) => set({ note: e.target.value })}
          maxLength={MAX_NOTE}
          rows={2}
          className="min-h-11 rounded-xl border border-slate-300 bg-white p-3 text-base outline-none focus-visible:ring-2 focus-visible:ring-brand-600"
        />
      </div>
      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      <div className="flex gap-2">
        <Button type="submit" className="flex-1">Guardar</Button>
        <Button variant="secondary" onClick={onClose}>Cancelar</Button>
      </div>
      <Button variant="secondary" className="text-red-700" onClick={onAskDelete}>Borrar producto</Button>
    </form>
  )
}
