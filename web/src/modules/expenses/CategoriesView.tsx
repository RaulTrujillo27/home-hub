import { useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { EmptyState } from '../../ui/EmptyState'
import { ErrorState } from '../../ui/ErrorState'
import { Field, Select } from '../../ui/form'
import { Sheet } from '../../ui/Sheet'
import { Skeleton } from '../../ui/Skeleton'
import { categoriesQuery, expensesErrorMessage, MAX_CATEGORY, type Category } from './api'
import { CATEGORY_GONE, moveItem, useDeleteCategory, useReorderCategories, useSaveCategory } from './hooks'

type Props = { householdId: string; onSaid: (text: string) => void }

const label = (c: Category) => `${c.icon ? `${c.icon} ` : ''}${c.name}`

/** D2: any member creates, renames, changes the icon, orders and deletes categories («Otros» stays). */
export function CategoriesView({ householdId, onSaid }: Props) {
  const q = useQuery(categoriesQuery(householdId))
  const reorder = useReorderCategories(householdId)
  const [editing, setEditing] = useState<{ category: Category | null } | null>(null)
  const list = q.data ?? []

  function move(i: number, delta: -1 | 1) {
    const next = moveItem(list, i, delta)
    const moved = list[i]!
    reorder.mutate(next, { onSuccess: () => onSaid(`${moved.name} pasa al puesto ${i + delta + 1}.`) })
  }

  return (
    <section aria-labelledby="categories-title" className="flex flex-col gap-4">
      <div className="flex items-center justify-between gap-2">
        <h2 id="categories-title" className="text-lg font-semibold">Categorías</h2>
        <Button variant="secondary" onClick={() => setEditing({ category: null })}>Nueva categoría</Button>
      </div>
      {q.isPending && <Skeleton label="Cargando categorías…" />}
      {q.isError && <ErrorState message={expensesErrorMessage(q.error, { hub: true })} onRetry={() => void q.refetch()} />}
      {q.isSuccess && !list.length && <EmptyState icon="🏷️" title="Aún no hay categorías" />}
      {reorder.error && <p role="alert" className="text-sm font-medium text-red-700">{expensesErrorMessage(reorder.error)}</p>}
      {list.length > 0 && (
        <ol aria-labelledby="categories-title" className="flex flex-col gap-1">
          {list.map((c, i) => (
            <li key={c.id} className="flex min-h-12 items-center gap-1 rounded-xl border border-slate-200 bg-white pl-3">
              <span className="min-w-0 flex-1 truncate">
                <span className="sr-only">{`${i + 1}. `}</span>
                {c.icon && <span aria-hidden="true">{`${c.icon} `}</span>}
                {c.name}
              </span>
              <Button variant="ghost" className="min-w-11 px-3" disabled={i === 0 || reorder.isPending} onClick={() => move(i, -1)} aria-label={`Subir ${c.name}`}>
                <span aria-hidden="true">↑</span>
              </Button>
              <Button variant="ghost" className="min-w-11 px-3" disabled={i === list.length - 1 || reorder.isPending} onClick={() => move(i, 1)} aria-label={`Bajar ${c.name}`}>
                <span aria-hidden="true">↓</span>
              </Button>
              <Button variant="ghost" className="min-w-11 px-3" onClick={() => setEditing({ category: c })} aria-label={`Editar ${c.name}`}>
                <span aria-hidden="true">✎</span>
              </Button>
            </li>
          ))}
        </ol>
      )}
      {editing && (
        <Sheet open onClose={() => setEditing(null)} title={editing.category ? 'Editar categoría' : 'Nueva categoría'}>
          <CategoryForm
            householdId={householdId}
            category={editing.category}
            categories={list}
            onCancel={() => setEditing(null)}
            onDone={(text) => {
              setEditing(null)
              onSaid(text)
            }}
          />
        </Sheet>
      )}
    </section>
  )
}

type FormProps = { householdId: string; category: Category | null; categories: Category[]; onCancel: () => void; onDone: (text: string) => void }

function CategoryForm({ householdId, category, categories, onCancel, onDone }: FormProps) {
  const nextOrder = Math.min(10000, categories.reduce((max, c) => Math.max(max, c.order + 1), 0))
  const save = useSaveCategory(householdId, category, nextOrder)
  const [name, setName] = useState(category?.name ?? '')
  const [icon, setIcon] = useState(category?.icon ?? '')
  const [invalid, setInvalid] = useState<string | null>(null)
  const [deleting, setDeleting] = useState(false)
  const error = save.error ? expensesErrorMessage(save.error, { notFound: CATEGORY_GONE }) : null

  function submit(e: FormEvent) {
    e.preventDefault()
    const clean = name.trim()
    const problem = clean ? null : 'Escribe el nombre de la categoría.'
    setInvalid(problem)
    if (!problem) save.mutate({ name: clean, icon: icon.trim() }, { onSuccess: () => onDone('Categoría guardada.') })
  }

  if (category && deleting) {
    return <DeleteCategory householdId={householdId} category={category} categories={categories} onBack={() => setDeleting(false)} onDone={onDone} />
  }

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <Field label="Nombre" value={name} onChange={(e) => setName(e.target.value)} maxLength={MAX_CATEGORY} autoFocus error={invalid} />
      <Field label="Icono (un emoji, opcional)" value={icon} onChange={(e) => setIcon(e.target.value)} maxLength={16} autoComplete="off" />
      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      <div className="flex gap-2">
        <Button type="submit" className="flex-1" disabled={save.isPending}>{save.isPending ? 'Guardando…' : 'Guardar'}</Button>
        <Button variant="secondary" onClick={onCancel} disabled={save.isPending}>Cancelar</Button>
      </div>
      {category?.is_default && (
        <p className="text-sm text-slate-600">{`«${category.name}» no se puede borrar: es donde van los gastos de las categorías que se borran.`}</p>
      )}
      {category && !category.is_default && (
        <Button variant="ghost" className="self-start text-red-700" onClick={() => setDeleting(true)} disabled={save.isPending}>Borrar categoría</Button>
      )}
    </form>
  )
}

type DeleteProps = { householdId: string; category: Category; categories: Category[]; onBack: () => void; onDone: (text: string) => void }

function DeleteCategory({ householdId, category, categories, onBack, onDone }: DeleteProps) {
  const targets = categories.filter((c) => c.id !== category.id)
  const [moveTo, setMoveTo] = useState(targets.find((c) => c.is_default)?.id ?? targets[0]?.id ?? '')
  const remove = useDeleteCategory(householdId, category)
  const error = remove.error ? expensesErrorMessage(remove.error, { hub: true }) : null

  function confirm() {
    const target = targets.find((c) => c.id === moveTo)
    remove.mutate(moveTo, {
      onSuccess: (moved) =>
        onDone(moved > 0 ? `Categoría borrada. ${moved === 1 ? '1 gasto movido' : `${moved} gastos movidos`} a ${target?.name ?? 'otra categoría'}.` : 'Categoría borrada.'),
    })
  }

  return (
    <div className="flex flex-col gap-4">
      <p className="text-slate-800">{`¿Borrar «${category.name}»? Sus gastos no se borran: pasan a la categoría que elijas.`}</p>
      <Select label="Mover sus gastos a" value={moveTo} onChange={(e) => setMoveTo(e.target.value)} autoFocus>
        {targets.map((c) => <option key={c.id} value={c.id}>{label(c)}</option>)}
      </Select>
      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      <div className="flex gap-2">
        <Button variant="danger" className="flex-1" disabled={remove.isPending || !moveTo} onClick={confirm}>
          {remove.isPending ? 'Borrando…' : 'Sí, borrar'}
        </Button>
        <Button variant="secondary" onClick={onBack} disabled={remove.isPending}>No, volver</Button>
      </div>
    </div>
  )
}
