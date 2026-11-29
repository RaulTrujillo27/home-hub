import { Button } from '../../ui/Button'
import { usePerson } from '../contract'
import type { Shopping } from './hooks'
import type { Notice } from './model'

const pendingText = (n: number) => (n === 1 ? '1 cambio sin enviar' : `${n} cambios sin enviar`)

/** Connection, storage and sync state of the list, plus refused changes (never only by color). */
export function SyncBar({ householdId, shop }: { householdId: string; shop: Shopping }) {
  const { data, status, online } = shop
  const pending = data?.pending ?? 0
  return (
    <div className="flex flex-col gap-2">
      {!online && (
        <p className="rounded-2xl border border-slate-300 bg-slate-100 p-3 text-sm text-slate-800">
          <strong>Sin conexión:</strong> los cambios se guardan en este dispositivo y se enviarán al volver la red.
        </p>
      )}
      {!status.persistent && (
        <p className="rounded-2xl border border-amber-300 bg-amber-50 p-3 text-sm text-amber-900">
          Este dispositivo no permite guardar la lista (modo privado o sin espacio). Funciona solo con conexión y lo que no se haya enviado se pierde al cerrar la app.
        </p>
      )}
      <p role="status" aria-live="polite" className="text-sm text-slate-700">
        {pending > 0 ? (
          <span className="inline-flex items-center gap-1 font-medium text-amber-900">
            <span aria-hidden="true">⏳</span>
            {pendingText(pending)}
            {status.syncing && online ? ' · enviando…' : ''}
          </span>
        ) : status.syncing ? (
          'Actualizando…'
        ) : data?.syncedAt ? (
          <span className="inline-flex items-center gap-1"><span aria-hidden="true">✓</span> Todo guardado</span>
        ) : null}
      </p>
      {status.error && data?.syncedAt && <p role="alert" className="text-sm font-medium text-red-700">{status.error}</p>}
      {!!data?.notices.length && <Notices householdId={householdId} notices={data.notices} shop={shop} />}
    </div>
  )
}

function Notices({ householdId, notices, shop }: { householdId: string; notices: Notice[]; shop: Shopping }) {
  const person = usePerson(householdId)
  return (
    <ul role="alert" aria-label="Avisos de la lista" className="flex flex-col gap-2">
      {notices.map((n) => (
        <li key={n.id} className="flex items-start gap-2 rounded-2xl border border-red-200 bg-red-50 p-3">
          <p className="min-w-0 flex-1 break-words text-red-900">
            {n.kind === 'deleted' ? `${person(n.by).name} borró «${n.label}».` : `No se ha guardado «${n.label}»: ${n.reason}`}
          </p>
          <Button variant="ghost" className="shrink-0 px-3" aria-label={`Cerrar aviso sobre ${n.label}`} onClick={() => shop.run((e) => e.dismissNotice(n.id!))}>
            Cerrar
          </Button>
        </li>
      ))}
    </ul>
  )
}
