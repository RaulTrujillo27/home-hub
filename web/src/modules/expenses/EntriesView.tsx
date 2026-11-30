import { useState } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { EmptyState } from '../../ui/EmptyState'
import { ErrorState } from '../../ui/ErrorState'
import { Select } from '../../ui/form'
import { Skeleton } from '../../ui/Skeleton'
import { useMembership, usePerson } from '../contract'
import {
  categoriesQuery, entriesQuery, expensesErrorMessage, filteredTotal, NO_FILTERS, reportQuery, UNASSIGNED,
  type Category, type Entry, type Filters,
} from './api'
import { useHouseholdMoney, usePayerName } from './hooks'
import { formatMoney } from './money'
import { PeriodNav } from './PeriodNav'
import { dayLabel, groupByDay, monthLabel, monthName, shiftMonth, type Month } from './period'

type Props = { householdId: string; month: Month; onMonth: (m: Month) => void; onAdd: () => void; onEdit: (e: Entry) => void }

const errorOf = (err: unknown) => expensesErrorMessage(err, { hub: true })

/** The month's entries grouped by day, with its total and the category/payer filters (D1). */
export function EntriesView({ householdId, month, onMonth, onAdd, onEdit }: Props) {
  const { timeZone, currency } = useHouseholdMoney(householdId)
  const [filters, setFilters] = useState<Filters>(NO_FILTERS)
  const entries = useInfiniteQuery(entriesQuery(householdId, month, timeZone, filters))
  const report = useQuery(reportQuery(householdId, { month }))
  const categories = useQuery(categoriesQuery(householdId))
  const { members } = useMembership(householdId)
  const person = usePerson(householdId)
  const payer = usePayerName(householdId)

  const items = entries.data?.pages.flatMap((p) => p.items) ?? []
  const loading = entries.isPending || (entries.isSuccess && (members.isPending || categories.isPending))
  const byId = new Map((categories.data ?? []).map((c) => [c.id, c]))
  const filtered = !!(filters.category || filters.paidBy)
  const subtotal = filteredTotal(report.data, filters)
  const retry = () => {
    void entries.refetch()
    if (report.isError) void report.refetch()
  }

  return (
    <section aria-label="Gastos del mes" className="flex flex-col gap-4">
      <PeriodNav label={monthLabel(month)} unit="Mes" onPrevious={() => onMonth(shiftMonth(month, -1))} onNext={() => onMonth(shiftMonth(month, 1))} />
      {report.isSuccess && report.data.count > 0 && (
        <div className="rounded-2xl border border-slate-200 bg-white p-4">
          <p className="text-slate-700">
            {`Total de ${monthLabel(month)}: `}
            <strong className="block text-3xl text-slate-900">{formatMoney(report.data.total, currency)}</strong>
          </p>
          {subtotal !== null && <p className="text-sm text-slate-700">{`Con este filtro: ${formatMoney(subtotal, currency)}`}</p>}
        </div>
      )}
      {/* Offline, both fail: one notice (the list's), whose Reintentar also reloads the total. */}
      {report.isError && !entries.isError && <ErrorState message={errorOf(report.error)} onRetry={() => void report.refetch()} />}
      <div className="grid grid-cols-2 gap-2">
        <Select label="Categoría" value={filters.category} onChange={(e) => setFilters({ ...filters, category: e.target.value })}>
          <option value="">Todas</option>
          {categories.data?.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
        </Select>
        <Select label="Pagado por" value={filters.paidBy} onChange={(e) => setFilters({ ...filters, paidBy: e.target.value })}>
          <option value="">Todos</option>
          {members.data?.map((m) => <option key={m.user} value={m.user}>{person(m.user).name}</option>)}
          <option value={UNASSIGNED}>Sin indicar</option>
        </Select>
      </div>
      {loading && !entries.isError && <Skeleton label="Cargando gastos…" />}
      {entries.isError && <ErrorState message={errorOf(entries.error)} onRetry={retry} />}
      {!loading && entries.isSuccess && !items.length && !filtered && (
        <EmptyState icon="🧾" title={`Aún no hay gastos en ${monthName(month)}`} action={<Button onClick={onAdd}>Añadir el primer gasto</Button>}>
          Apunta lo que gasta la casa para ver en qué se va el dinero cada mes.
        </EmptyState>
      )}
      {!loading && entries.isSuccess && !items.length && filtered && (
        <EmptyState
          icon="🔍"
          title={emptyFilterTitle(filters, byId, (id) => (id === UNASSIGNED ? 'Sin indicar' : person(id).name), month)}
          action={<Button variant="secondary" onClick={() => setFilters(NO_FILTERS)}>Quitar filtros</Button>}
        />
      )}
      {!loading && items.length > 0 && (
        <div className="flex flex-col gap-4">
          {groupByDay(items, timeZone).map((g) => (
            <section key={g.day} aria-labelledby={`day-${g.day}`} className="flex flex-col gap-2">
              <h3 id={`day-${g.day}`} className="text-sm font-semibold text-slate-600 first-letter:uppercase">{dayLabel(g.day)}</h3>
              <ul className="flex flex-col gap-2">
                {g.items.map((e) => (
                  <li key={e.id}>
                    <EntryRow entry={e} category={byId.get(e.category)} payer={payer(e.paid_by)} currency={currency} onEdit={onEdit} />
                  </li>
                ))}
              </ul>
            </section>
          ))}
          {entries.hasNextPage && (
            <Button variant="secondary" disabled={entries.isFetchingNextPage} onClick={() => void entries.fetchNextPage()}>
              {entries.isFetchingNextPage ? 'Cargando…' : 'Cargar más'}
            </Button>
          )}
        </div>
      )}
    </section>
  )
}

function emptyFilterTitle(f: Filters, byId: Map<string, Category>, who: (id: string) => string, month: Month) {
  const when = `en ${monthName(month)}`
  if (f.category && f.paidBy) return `No hay gastos con estos filtros ${when}`
  if (f.category) return `No hay gastos de ${byId.get(f.category)?.name ?? 'esa categoría'} ${when}`
  return f.paidBy === UNASSIGNED ? `No hay gastos sin indicar quién pagó ${when}` : `No hay gastos de ${who(f.paidBy)} ${when}`
}

type RowProps = { entry: Entry; category: Category | undefined; payer: string; currency: string; onEdit: (e: Entry) => void }

function EntryRow({ entry, category, payer, currency, onEdit }: RowProps) {
  return (
    <button
      type="button"
      onClick={() => onEdit(entry)}
      className="flex min-h-14 w-full items-center gap-3 rounded-2xl border border-slate-200 bg-white p-3 text-left outline-none focus-visible:ring-2 focus-visible:ring-brand-600 active:bg-slate-50"
    >
      <span aria-hidden="true" className="text-2xl">{category?.icon || '🧾'}</span>
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="truncate font-medium text-slate-900">{entry.description}</span>
        <span className="truncate text-sm text-slate-600">{`${category?.name ?? 'Sin categoría'} · ${payer}`}</span>
      </span>
      <span className="shrink-0 font-semibold tabular-nums text-slate-900">{formatMoney(entry.amount, currency)}</span>
    </button>
  )
}
