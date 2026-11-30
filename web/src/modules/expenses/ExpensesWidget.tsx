import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Button } from '../../ui/Button'
import { ErrorState } from '../../ui/ErrorState'
import { Sheet } from '../../ui/Sheet'
import { Skeleton } from '../../ui/Skeleton'
import type { WidgetProps } from '../contract'
import { EXPENSES_ID, expensesErrorMessage, reportQuery } from './api'
import { EntryForm } from './EntryForm'
import { useHouseholdMoney } from './hooks'
import { formatMoney } from './money'
import { currentMonth } from './period'

const linkCls =
  'flex min-h-11 items-center rounded-xl px-3 font-semibold text-brand-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600'

/** Panel card (D9): spent this month, the top category and a quick "Añadir gasto". */
export function ExpensesWidget({ householdId }: WidgetProps) {
  const { timeZone, currency } = useHouseholdMoney(householdId)
  const q = useQuery(reportQuery(householdId, { month: currentMonth(timeZone) }))
  const [adding, setAdding] = useState(false)
  const [said, setSaid] = useState('')
  const link = { to: '/h/$householdId/$moduleId', params: { householdId, moduleId: EXPENSES_ID } } as const

  if (q.isPending) return <Skeleton label="Cargando gastos…" lines={2} />
  if (q.isError) return <ErrorState message={expensesErrorMessage(q.error, { hub: true })} onRetry={() => void q.refetch()} />
  const top = q.data.byCategory[0]

  return (
    <div className="flex flex-col gap-2">
      {q.data.count === 0 ? (
        <p className="text-slate-600">Aún no hay gastos este mes.</p>
      ) : (
        <>
          <p className="text-slate-700">
            {'Gastado este mes: '}
            <strong className="block text-2xl text-slate-900">{formatMoney(q.data.total, currency)}</strong>
          </p>
          {top && (
            <p className="text-sm text-slate-700">
              {'Más gasto: '}
              {top.icon && <span aria-hidden="true">{`${top.icon} `}</span>}
              {`${top.name} (${formatMoney(top.total, currency)})`}
            </p>
          )}
        </>
      )}
      <div className="flex flex-wrap items-center gap-2">
        <Button onClick={() => setAdding(true)}>Añadir gasto</Button>
        <Link {...link} className={linkCls}>Ver gastos</Link>
      </div>
      <p role="status" aria-live="polite" className="sr-only">{said}</p>
      {adding && (
        <Sheet open onClose={() => setAdding(false)} title="Añadir gasto">
          <EntryForm
            householdId={householdId}
            entry={null}
            onCancel={() => setAdding(false)}
            onDone={(text) => {
              setAdding(false)
              setSaid(text)
            }}
          />
        </Sheet>
      )}
    </div>
  )
}
