import { useId, useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { EmptyState } from '../../ui/EmptyState'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton } from '../../ui/Skeleton'
import { useMembership } from '../contract'
import { downloadCsv, expensesErrorMessage, reportQuery, type Period, type Report } from './api'
import { useHouseholdMoney, usePayerName } from './hooks'
import { formatMoney, percentOf } from './money'
import { PeriodNav } from './PeriodNav'
import { monthLabel, monthName, shiftMonth, type Month } from './period'

type Props = { householdId: string; month: Month; onMonth: (m: Month) => void }

const errorOf = (err: unknown) => expensesErrorMessage(err, { hub: true })

/** D3: month (total, vs previous, by category and person) or year (12 months, by category). D4: CSV. */
export function ReportView({ householdId, month, onMonth }: Props) {
  const { currency } = useHouseholdMoney(householdId)
  const [mode, setMode] = useState<'month' | 'year'>('month')
  const [year, setYear] = useState(() => Number(month.slice(0, 4)))
  const period: Period = mode === 'month' ? { month } : { year }
  const label = mode === 'month' ? monthLabel(month) : String(year)
  const q = useQuery(reportQuery(householdId, period))
  // Names in "Por persona" come from the memberships: wait for them (a failure falls back to "Antiguo miembro").
  const { members } = useMembership(householdId)
  const loading = q.isPending || (q.isSuccess && members.isPending)
  const csv = useMutation({
    mutationFn: () => downloadCsv(householdId, period),
    throwOnError: (err) => errorOf(err) === null,
  })

  return (
    <section aria-label="Informe" className="flex flex-col gap-4">
      <div role="group" aria-label="Periodo" className="grid grid-cols-2 gap-1 rounded-2xl bg-slate-100 p-1">
        {(['month', 'year'] as const).map((m) => (
          <button
            key={m}
            type="button"
            aria-pressed={mode === m}
            onClick={() => setMode(m)}
            className="min-h-11 rounded-xl px-2 font-semibold text-slate-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600 aria-pressed:bg-white aria-pressed:text-brand-700 aria-pressed:shadow"
          >
            {m === 'month' ? 'Mes' : 'Año'}
          </button>
        ))}
      </div>
      {mode === 'month' ? (
        <PeriodNav label={label} unit="Mes" onPrevious={() => onMonth(shiftMonth(month, -1))} onNext={() => onMonth(shiftMonth(month, 1))} />
      ) : (
        <PeriodNav label={label} unit="Año" onPrevious={() => setYear(year - 1)} onNext={() => setYear(year + 1)} />
      )}
      {loading && <Skeleton label="Cargando informe…" />}
      {q.isError && <ErrorState message={errorOf(q.error)} onRetry={() => void q.refetch()} />}
      {!loading && q.isSuccess && q.data.count === 0 && (
        <EmptyState icon="📊" title={`No hay gastos en ${label}`}>
          Cuando apuntéis gastos en este periodo, aquí verás en qué se va el dinero.
        </EmptyState>
      )}
      {!loading && q.isSuccess && q.data.count > 0 && (
        <ReportData
          report={q.data}
          currency={currency}
          householdId={householdId}
          label={label}
          previousLabel={mode === 'month' ? `en ${monthName(shiftMonth(month, -1))}` : `en ${year - 1}`}
        />
      )}
      {q.isSuccess && q.data.count > 0 && (
        <div className="flex flex-col gap-2">
          <Button variant="secondary" disabled={csv.isPending} onClick={() => csv.mutate()}>
            {csv.isPending ? 'Preparando…' : 'Exportar CSV'}
          </Button>
          {csv.error && <p role="alert" className="text-sm font-medium text-red-700">{errorOf(csv.error)}</p>}
        </div>
      )}
    </section>
  )
}

type DataProps = { report: Report; currency: string; householdId: string; label: string; previousLabel: string }

function ReportData({ report, currency, householdId, label, previousLabel }: DataProps) {
  const payer = usePayerName(householdId)
  const money = (cents: number) => formatMoney(cents, currency)
  const diff = report.total - report.previousTotal
  const people = [
    ...report.byPerson.map((p) => ({ key: p.user, label: payer(p.user), amount: p.total })),
    ...(report.unassigned > 0 ? [{ key: '-', label: 'Sin indicar', amount: report.unassigned }] : []),
  ]
  return (
    <>
      <div className="rounded-2xl border border-slate-200 bg-white p-4">
        <p className="text-slate-700">
          {`Total de ${label}: `}
          <strong className="block text-3xl text-slate-900">{money(report.total)}</strong>
        </p>
        <p className="text-sm text-slate-700">
          {report.previousTotal === 0 && `No hubo gastos ${previousLabel}`}
          {report.previousTotal > 0 && diff > 0 && `${money(diff)} más que ${previousLabel}`}
          {report.previousTotal > 0 && diff < 0 && `${money(-diff)} menos que ${previousLabel}`}
          {report.previousTotal > 0 && diff === 0 && `Lo mismo que ${previousLabel}`}
        </p>
      </div>
      {report.months && (
        <BarList
          title="Por mes"
          dimEmpty
          total={report.total}
          currency={currency}
          rows={report.months.map((m) => ({ key: m.month, label: monthLabel(m.month, { short: true }), amount: m.total }))}
        />
      )}
      <BarList
        title="Por categoría"
        total={report.total}
        currency={currency}
        rows={report.byCategory.map((c) => ({ key: c.category, icon: c.icon, label: c.name, amount: c.total }))}
      />
      {report.period === 'month' && <BarList title="Por persona" total={report.total} currency={currency} rows={people} />}
    </>
  )
}

type Row = { key: string; label: string; icon?: string; amount: number }

/** Horizontal CSS bars; each row also says its amount and share (never length or color alone). */
function BarList({ title, rows, total, currency, dimEmpty = false }: { title: string; rows: Row[]; total: number; currency: string; dimEmpty?: boolean }) {
  const id = useId()
  return (
    <section className="flex flex-col gap-2">
      <h3 id={id} className="text-lg font-semibold">{title}</h3>
      <ul aria-labelledby={id} className="flex flex-col gap-3">
        {rows.map((r) => {
          const pct = percentOf(r.amount, total)
          return (
            <li key={r.key} data-empty={dimEmpty && r.amount === 0 ? 'true' : undefined} className="flex flex-col gap-1">
              <div className={`flex items-baseline justify-between gap-2 ${dimEmpty && r.amount === 0 ? 'text-slate-500' : ''}`}>
                <span className="min-w-0 truncate first-letter:uppercase">
                  {r.icon && <span aria-hidden="true">{`${r.icon} `}</span>}
                  {r.label}
                </span>
                <span className={`shrink-0 tabular-nums ${dimEmpty && r.amount === 0 ? 'text-slate-500' : 'text-slate-800'}`}>
                  <strong>{formatMoney(r.amount, currency)}</strong>
                  {` · ${pct} %`}
                </span>
              </div>
              <div aria-hidden="true" className="h-2.5 overflow-hidden rounded-full bg-slate-100">
                <div className="h-full rounded-full bg-brand-600" style={{ width: `${pct}%` }} />
              </div>
            </li>
          )
        })}
      </ul>
    </section>
  )
}
