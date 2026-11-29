import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { Sheet } from '../../ui/Sheet'
import { setCategoryOrder, shoppingErrorMessage } from './api'
import { categoryLabel, moveCategory, type Category } from './model'

type Props = { householdId: string; order: Category[]; online: boolean; onSaved: () => void; onClose: () => void }

/** D2: the household orders the fixed categories as in its supermarket, with up/down buttons (not only dragging). */
export function CategoryOrderSheet({ householdId, order, online, onSaved, onClose }: Props) {
  const [draft, setDraft] = useState(order)
  const save = useMutation({
    mutationFn: () => setCategoryOrder(householdId, draft),
    onSuccess: () => {
      onSaved()
      onClose()
    },
    throwOnError: (err) => shoppingErrorMessage(err, { hub: true }) === null,
  })
  const error = save.error ? shoppingErrorMessage(save.error, { hub: true }) : null

  return (
    <Sheet open onClose={onClose} title="Orden de las categorías">
      <p className="text-sm text-slate-600">Ordénalas como estén en tu súper: la lista se agrupa en este orden para toda la casa.</p>
      {!online && <p role="status" className="rounded-xl bg-slate-100 p-3 text-sm text-slate-800">Necesitas conexión para cambiar el orden.</p>}
      <ol className="flex flex-col gap-1">
        {draft.map((c, i) => (
          <li key={c} className="flex min-h-12 items-center gap-1 rounded-xl border border-slate-200 pl-3">
            <span className="min-w-0 flex-1">{`${i + 1}. ${categoryLabel(c)}`}</span>
            <Button variant="ghost" className="px-3" disabled={i === 0} onClick={() => setDraft(moveCategory(draft, i, -1))} aria-label={`Subir ${categoryLabel(c)}`}>
              <span aria-hidden="true">↑</span>
            </Button>
            <Button variant="ghost" className="px-3" disabled={i === draft.length - 1} onClick={() => setDraft(moveCategory(draft, i, 1))} aria-label={`Bajar ${categoryLabel(c)}`}>
              <span aria-hidden="true">↓</span>
            </Button>
          </li>
        ))}
      </ol>
      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      <div className="flex gap-2">
        <Button className="flex-1" disabled={!online || save.isPending} onClick={() => save.mutate()}>
          {save.isPending ? 'Guardando…' : 'Guardar orden'}
        </Button>
        <Button variant="secondary" onClick={onClose}>Cancelar</Button>
      </div>
    </Sheet>
  )
}
