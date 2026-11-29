import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton } from '../../ui/Skeleton'
import type { WidgetProps } from '../contract'
import { AddItemForm } from './AddItemForm'
import { useLists, useShopping } from './hooks'
import { SHOPPING_ID } from './model'

const linkCls =
  'flex min-h-11 items-center self-start rounded-xl px-3 font-semibold text-brand-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600'

/** Panel card (D6): products pending in "Súper" and a quick add to it; also offline. */
export function ShoppingWidget({ householdId }: WidgetProps) {
  const shop = useShopping(householdId)
  const { data, status, online, loading } = shop
  const { defaultList } = useLists(data)
  const [said, setSaid] = useState('')
  const link = { to: '/h/$householdId/$moduleId', params: { householdId, moduleId: SHOPPING_ID } } as const

  if (status.gone) return <p className="text-slate-600">Ya no tienes acceso a la lista de la compra de esta casa.</p>
  if (loading) return <Skeleton label="Cargando la lista…" lines={2} />
  if (!data?.syncedAt && !defaultList) {
    return (
      <ErrorState
        message={online ? status.error : 'Sin conexión. Abre la lista una vez con conexión para tenerla también sin red.'}
        onRetry={() => shop.run((e) => e.sync())}
      />
    )
  }
  if (!defaultList) return <p className="text-slate-600">No hay listas.</p>
  const pending = data!.items.filter((i) => i.list === defaultList.id && !i.checked).length
  const unsent = data!.pending

  return (
    <div className="flex flex-col gap-2">
      <p className="text-slate-800">
        {pending ? (
          <><strong className="text-2xl">{pending}</strong>{` ${pending === 1 ? 'producto pendiente' : 'productos pendientes'} en ${defaultList.name}`}</>
        ) : (
          `Nada pendiente en ${defaultList.name}.`
        )}
      </p>
      {(!online || unsent > 0) && (
        <p className="text-sm text-slate-600">
          {!online && 'Sin conexión. '}
          {unsent > 0 && <span className="font-medium text-amber-900"><span aria-hidden="true">⏳ </span>{unsent === 1 ? '1 cambio sin enviar' : `${unsent} cambios sin enviar`}</span>}
        </p>
      )}
      <AddItemForm
        label={`Añadir a ${defaultList.name}`}
        items={data!.items}
        listId={defaultList.id}
        suggestions={data!.suggestions}
        online={online}
        onAdd={(item) => {
          shop.run((e) => e.addItem({ ...item, list: defaultList.id }))
          setSaid(`${item.name}: añadido a ${defaultList.name}.`)
        }}
      />
      <p aria-live="polite" className="sr-only">{said}</p>
      <Link {...link} className={linkCls}>Abrir la lista</Link>
    </div>
  )
}
