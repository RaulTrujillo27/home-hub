import { useId, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { EmptyState } from '../../ui/EmptyState'
import { ErrorState } from '../../ui/ErrorState'
import { Select } from '../../ui/form'
import { Sheet } from '../../ui/Sheet'
import { Skeleton } from '../../ui/Skeleton'
import { useHouseholdId } from '../contract'
import { AddItemForm } from './AddItemForm'
import { deleteSuggestion, shoppingErrorMessage } from './api'
import { CategoryOrderSheet } from './CategoryOrderSheet'
import { useLists, useShopping, type Shopping } from './hooks'
import { ItemRow } from './ItemRow'
import { ItemSheet } from './ItemSheet'
import { ListsSheet } from './ListsSheet'
import { groupItems, type Item, type ShoppingList } from './model'
import { SyncBar } from './SyncBar'

type Open = { kind: 'item'; id: string } | { kind: 'lists' } | { kind: 'order' } | { kind: 'clear' } | null

const OFFLINE_EMPTY =
  'Sin conexión. Este dispositivo aún no tiene una copia de la lista: ábrela una vez con conexión y después podrás usarla sin red.'

/** /h/$householdId/shopping: the list, usable offline and updated live. */
export function ShoppingPage() {
  const householdId = useHouseholdId()
  const shop = useShopping(householdId)
  const { data, status, online, loading } = shop
  const { lists, defaultList } = useLists(data)
  const [listId, setListId] = useState('')
  const current = lists.find((l) => l.id === listId) ?? defaultList

  return (
    <main className="mx-auto flex max-w-md flex-col gap-4 px-4 py-6">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-3xl font-bold tracking-tight">Lista de la compra</h1>
      </div>
      {status.gone ? (
        <EmptyState icon="🔒" title="Ya no tienes acceso a esta lista">
          Te han quitado de la casa o se ha desactivado la lista de la compra. Los datos guardados en este dispositivo se han borrado.
        </EmptyState>
      ) : loading ? (
        <Skeleton label="Cargando la lista…" />
      ) : !data?.syncedAt && !lists.length ? (
        <ErrorState message={online ? status.error : OFFLINE_EMPTY} onRetry={() => shop.run((e) => e.sync())} />
      ) : !current ? (
        <EmptyState icon="🛒" title="No hay listas">Quien gestiona la casa puede volver a activar la lista de la compra.</EmptyState>
      ) : (
        <ListView householdId={householdId} shop={shop} lists={lists} current={current} onSelectList={setListId} />
      )}
    </main>
  )
}

type ViewProps = { householdId: string; shop: Shopping; lists: ShoppingList[]; current: ShoppingList; onSelectList: (id: string) => void }

function ListView({ householdId, shop, lists, current, onSelectList }: ViewProps) {
  const data = shop.data!
  const [open, setOpen] = useState<Open>(null)
  const [said, setSaid] = useState('')
  const checkedTitle = useId()
  const { groups, checked } = groupItems(data.items, current.id, data.order)
  const editing = open?.kind === 'item' ? data.items.find((i) => i.id === open.id) : undefined
  const close = () => setOpen(null)
  const resync = () => shop.run((e) => e.sync())

  const clear = useMutation({
    mutationFn: () => shop.engine!.clearChecked(current.id),
    onSuccess: (n) => {
      setSaid(n === 1 ? 'Se ha quitado 1 producto marcado.' : `Se han quitado ${n} productos marcados.`)
      close()
    },
    throwOnError: (err) => shoppingErrorMessage(err, { hub: true }) === null,
  })
  const forget = useMutation({
    mutationFn: (id: string) => deleteSuggestion(householdId, id),
    onSuccess: resync,
    throwOnError: (err) => shoppingErrorMessage(err, { hub: true }) === null,
  })

  function toggle(item: Item) {
    shop.run((e) => e.toggleChecked(item.id))
    setSaid(item.checked ? `${item.name}: desmarcado.` : `${item.name}: marcado.`)
  }

  return (
    <>
      <SyncBar householdId={householdId} shop={shop} />
      <div className="flex items-end gap-2">
        {lists.length > 1 ? (
          <div className="min-w-0 flex-1">
            <Select label="Lista" value={current.id} onChange={(e) => onSelectList(e.target.value)}>
              {lists.map((l) => <option key={l.id} value={l.id}>{l.name}</option>)}
            </Select>
          </div>
        ) : (
          <h2 className="min-w-0 flex-1 break-words text-xl font-semibold">{current.name}</h2>
        )}
        <Button variant="secondary" className="px-3" onClick={() => setOpen({ kind: 'lists' })}>Listas</Button>
        <Button variant="secondary" className="px-3" onClick={() => setOpen({ kind: 'order' })} aria-label="Orden de las categorías">Orden</Button>
      </div>
      <div className="sticky top-[calc(3.5rem+env(safe-area-inset-top))] z-[5] -mx-4 bg-slate-50 px-4 py-2">
        <AddItemForm
          details
          items={data.items}
          listId={current.id}
          suggestions={data.suggestions}
          online={shop.online}
          onAdd={(item) => {
            shop.run((e) => e.addItem({ ...item, list: current.id }))
            setSaid(`${item.name}: añadido.`)
          }}
          onOpen={(item) => setOpen({ kind: 'item', id: item.id })}
          onForget={(s) => forget.mutate(s.id)}
        />
        {forget.error && <p role="alert" className="text-sm font-medium text-red-700">{shoppingErrorMessage(forget.error, { hub: true })}</p>}
      </div>
      {!groups.length && !checked.length && (
        <EmptyState icon="🛒" title="La lista está vacía">Escribe arriba lo que haga falta comprar.</EmptyState>
      )}
      {!groups.length && !!checked.length && <p className="text-slate-600">No queda nada por comprar.</p>}
      {groups.map((g) => (
        <section key={g.key} aria-label={g.label} className="flex flex-col gap-2">
          <h3 className="text-sm font-semibold uppercase tracking-wide text-slate-600">{g.label}</h3>
          <ul className="flex flex-col gap-2">
            {g.items.map((i) => (
              <ItemRow key={i.id} householdId={householdId} item={i} onToggle={toggle} onEdit={() => setOpen({ kind: 'item', id: i.id })} />
            ))}
          </ul>
        </section>
      ))}
      {!!checked.length && (
        <section aria-labelledby={checkedTitle} className="flex flex-col gap-2">
          <div className="flex items-center justify-between gap-2">
            <h3 id={checkedTitle} className="text-sm font-semibold uppercase tracking-wide text-slate-600">{`Marcados (${checked.length})`}</h3>
            <Button variant="secondary" className="px-3" onClick={() => setOpen({ kind: 'clear' })}>Vaciar marcados</Button>
          </div>
          <ul className="flex flex-col gap-2">
            {checked.map((i) => (
              <ItemRow key={i.id} householdId={householdId} item={i} onToggle={toggle} onEdit={() => setOpen({ kind: 'item', id: i.id })} />
            ))}
          </ul>
        </section>
      )}
      <p aria-live="polite" className="sr-only">{said}</p>

      {editing && (
        <ItemSheet
          item={editing}
          lists={lists}
          onClose={close}
          onSave={(fields) => {
            shop.run((e) => e.updateItem(editing.id, fields))
            setSaid(`${fields.name ?? editing.name}: guardado.`)
            close()
          }}
          onDelete={() => {
            shop.run((e) => e.deleteItem(editing.id))
            setSaid(`${editing.name}: borrado.`)
            close()
          }}
        />
      )}
      {open?.kind === 'clear' && (
        <Sheet open onClose={close} title={`¿Vaciar los marcados de «${current.name}»?`}>
          <p>{checked.length === 1 ? 'Se quitará 1 producto marcado' : `Se quitarán ${checked.length} productos marcados`} de esta lista para toda la casa. Las demás listas no cambian.</p>
          {clear.error && <p role="alert" className="text-sm font-medium text-red-700">{shoppingErrorMessage(clear.error, { hub: true })}</p>}
          <div className="flex gap-2">
            <Button variant="danger" className="flex-1" disabled={clear.isPending} onClick={() => clear.mutate()}>
              {clear.isPending ? 'Vaciando…' : 'Sí, vaciar'}
            </Button>
            <Button variant="secondary" autoFocus onClick={close}>Cancelar</Button>
          </div>
        </Sheet>
      )}
      {open?.kind === 'lists' && (
        <ListsSheet householdId={householdId} lists={lists} items={data.items} online={shop.online} onChanged={resync} onClose={close} />
      )}
      {open?.kind === 'order' && (
        <CategoryOrderSheet householdId={householdId} order={data.order} online={shop.online} onSaved={resync} onClose={close} />
      )}
    </>
  )
}
