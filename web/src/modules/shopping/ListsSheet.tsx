import { useState, type FormEvent } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { Field } from '../../ui/form'
import { Sheet } from '../../ui/Sheet'
import { createList, deleteList, shoppingErrorMessage, updateList } from './api'
import { MAX_LIST_NAME, type Item, type ShoppingList } from './model'

type Props = {
  householdId: string
  /** In order. */
  lists: ShoppingList[]
  items: Item[]
  online: boolean
  /** After a change: reload from the server. */
  onChanged: () => void
  onClose: () => void
}

type Op =
  | { kind: 'create'; name: string }
  | { kind: 'rename'; list: ShoppingList; name: string }
  | { kind: 'move'; order: ShoppingList[] }
  | { kind: 'delete'; list: ShoppingList }

const throwOnError = (err: Error) => shoppingErrorMessage(err) === null

function validName(name: string): string | null {
  const n = name.trim()
  if (!n) return 'Escribe el nombre de la lista.'
  if (n.length > MAX_LIST_NAME) return `El nombre admite hasta ${MAX_LIST_NAME} caracteres.`
  return null
}

/**
 * Manage the household's lists (D3, any member, D4): create, rename, reorder
 * and delete (not "Súper"; its products go with it, after confirming).
 * Needs a connection.
 */
export function ListsSheet({ householdId, lists, items, online, onChanged, onClose }: Props) {
  const [name, setName] = useState('')
  const [invalid, setInvalid] = useState<string | null>(null)
  const [renaming, setRenaming] = useState<{ id: string; name: string } | null>(null)
  const [deleting, setDeleting] = useState<ShoppingList | null>(null)
  const op = useMutation({
    mutationFn: async (o: Op) => {
      if (o.kind === 'create') await createList(householdId, o.name, Math.max(0, ...lists.map((l) => l.position)) + 1)
      if (o.kind === 'rename') await updateList(o.list.id, { name: o.name.trim() })
      if (o.kind === 'delete') await deleteList(o.list.id)
      if (o.kind === 'move') {
        // Positions by index; only the ones that change are saved.
        for (const [i, l] of o.order.entries()) if (l.position !== i) await updateList(l.id, { position: i })
      }
    },
    onSuccess: (_d, o) => {
      if (o.kind === 'create') setName('')
      if (o.kind === 'rename') setRenaming(null)
      if (o.kind === 'delete') setDeleting(null)
      onChanged()
    },
    throwOnError,
  })
  const error = invalid ?? (op.error ? shoppingErrorMessage(op.error) : null)

  function create(e: FormEvent) {
    e.preventDefault()
    const problem = validName(name)
    setInvalid(problem)
    if (!problem) op.mutate({ kind: 'create', name: name.trim() })
  }

  function rename(e: FormEvent, list: ShoppingList) {
    e.preventDefault()
    const problem = validName(renaming?.name ?? '')
    setInvalid(problem)
    if (!problem && renaming) op.mutate({ kind: 'rename', list, name: renaming.name })
  }

  function move(index: number, delta: -1 | 1) {
    const order = [...lists]
    const to = index + delta
    if (to < 0 || to >= order.length) return
    ;[order[index], order[to]] = [order[to]!, order[index]!]
    op.mutate({ kind: 'move', order })
  }

  if (deleting) {
    const count = items.filter((i) => i.list === deleting.id).length
    return (
      <Sheet open onClose={() => setDeleting(null)} title={`¿Borrar la lista «${deleting.name}»?`}>
        <p>{count === 1 ? 'También se borrará su producto.' : count ? `También se borrarán sus ${count} productos.` : 'La lista está vacía.'} Afecta a toda la casa.</p>
        {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
        <div className="flex gap-2">
          <Button variant="danger" className="flex-1" disabled={op.isPending || !online} onClick={() => op.mutate({ kind: 'delete', list: deleting })}>
            {op.isPending ? 'Borrando…' : 'Sí, borrar'}
          </Button>
          <Button variant="secondary" autoFocus onClick={() => setDeleting(null)}>Cancelar</Button>
        </div>
      </Sheet>
    )
  }

  return (
    <Sheet open onClose={onClose} title="Listas de la casa">
      {!online && <p role="status" className="rounded-xl bg-slate-100 p-3 text-sm text-slate-800">Necesitas conexión para crear, cambiar o borrar listas.</p>}
      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      <ul className="flex flex-col gap-2">
        {lists.map((l, i) => (
          <li key={l.id} className="flex flex-col gap-2 rounded-2xl border border-slate-200 p-3">
            {renaming?.id === l.id ? (
              <form onSubmit={(e) => rename(e, l)} noValidate className="flex flex-col gap-2">
                <Field label={`Nuevo nombre de «${l.name}»`} value={renaming.name} maxLength={MAX_LIST_NAME} autoFocus onChange={(e) => setRenaming({ id: l.id, name: e.target.value })} />
                <div className="flex gap-2">
                  <Button type="submit" className="flex-1" disabled={op.isPending || !online}>Guardar</Button>
                  <Button variant="secondary" onClick={() => setRenaming(null)}>Cancelar</Button>
                </div>
              </form>
            ) : (
              <>
                <p className="break-words font-semibold">
                  {l.name}
                  {l.is_default && <span className="font-normal text-slate-600"> · principal</span>}
                </p>
                <div className="flex flex-wrap gap-1">
                  <Button variant="secondary" className="px-3" disabled={!online || op.isPending} onClick={() => setRenaming({ id: l.id, name: l.name })} aria-label={`Renombrar ${l.name}`}>
                    Renombrar
                  </Button>
                  <Button variant="secondary" className="px-3" disabled={!online || op.isPending || i === 0} onClick={() => move(i, -1)} aria-label={`Subir ${l.name}`}>
                    <span aria-hidden="true">↑</span>
                  </Button>
                  <Button variant="secondary" className="px-3" disabled={!online || op.isPending || i === lists.length - 1} onClick={() => move(i, 1)} aria-label={`Bajar ${l.name}`}>
                    <span aria-hidden="true">↓</span>
                  </Button>
                  {!l.is_default && (
                    <Button variant="secondary" className="px-3 text-red-700" disabled={!online || op.isPending} onClick={() => setDeleting(l)} aria-label={`Borrar ${l.name}`}>
                      Borrar
                    </Button>
                  )}
                </div>
              </>
            )}
          </li>
        ))}
      </ul>
      <form onSubmit={create} noValidate className="flex flex-col gap-2">
        <Field label="Nueva lista" placeholder="Farmacia, Bricolaje…" value={name} maxLength={MAX_LIST_NAME} onChange={(e) => setName(e.target.value)} />
        <Button type="submit" disabled={!online || op.isPending}>{op.isPending && op.variables?.kind === 'create' ? 'Creando…' : 'Crear lista'}</Button>
      </form>
    </Sheet>
  )
}
