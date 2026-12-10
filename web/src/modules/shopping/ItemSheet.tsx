import { useState, type FormEvent } from 'react'
import { Button } from '../../ui/Button'
import { Field, Select } from '../../ui/form'
import { Sheet } from '../../ui/Sheet'
import { ItemDetailFields } from './ItemDetailFields'
import {
  draftFields,
  quantityInput,
  validateDraft,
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
      <ItemDetailFields
        draft={draft}
        onChange={set}
        afterCategory={
          lists.length > 1 && (
            <Select label="Lista" value={draft.list} onChange={(e) => set({ list: e.target.value })}>
              {lists.map((l) => <option key={l.id} value={l.id}>{l.name}</option>)}
            </Select>
          )
        }
      />
      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      <div className="flex gap-2">
        <Button type="submit" className="flex-1">Guardar</Button>
        <Button variant="secondary" onClick={onClose}>Cancelar</Button>
      </div>
      <Button variant="secondary" className="text-red-700" onClick={onAskDelete}>Borrar producto</Button>
    </form>
  )
}
