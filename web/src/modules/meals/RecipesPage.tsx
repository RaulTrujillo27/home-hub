import { useState } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { EmptyState } from '../../ui/EmptyState'
import { ErrorState } from '../../ui/ErrorState'
import { Field } from '../../ui/form'
import { Sheet } from '../../ui/Sheet'
import { Skeleton } from '../../ui/Skeleton'
import { useHouseholdId } from '../contract'
import { mealsErrorMessage, recipesQuery, tagsQuery } from './api'
import { recipeMeta, useDebounced } from './hooks'
import { MealsLink, SectionNav } from './links'
import { chipCls } from './parts'
import { recipePath, useGoTo } from './paths'
import { RecipeForm } from './RecipeForm'

/** /h/$householdId/meals/recipes: the recipe book, search by title or ingredient and one tag (D9). */
export function RecipesPage() {
  const householdId = useHouseholdId()
  // Remount per household so the search, the tag and an open sheet never carry over.
  return <RecipesHousehold key={householdId} householdId={householdId} />
}

function RecipesHousehold({ householdId }: { householdId: string }) {
  const [search, setSearch] = useState('')
  const [tag, setTag] = useState('')
  const [adding, setAdding] = useState(false)
  const goTo = useGoTo()

  return (
    <main className="mx-auto flex max-w-md flex-col gap-4 px-4 py-6 pb-24">
      <div className="flex items-center justify-between gap-2">
        <h1 className="text-3xl font-bold tracking-tight">Recetas</h1>
        <Button onClick={() => setAdding(true)}>Nueva receta</Button>
      </div>
      <SectionNav householdId={householdId} current="recipes" />
      <Field label="Buscar por título o ingrediente" type="search" value={search} onChange={(e) => setSearch(e.target.value)} autoComplete="off" />
      <TagFilter householdId={householdId} tag={tag} onTag={setTag} />
      <RecipeList
        householdId={householdId}
        search={search}
        tag={tag}
        onAdd={() => setAdding(true)}
        onClear={() => {
          setSearch('')
          setTag('')
        }}
      />
      {adding && (
        <Sheet open onClose={() => setAdding(false)} title="Nueva receta">
          <RecipeForm
            householdId={householdId}
            recipe={null}
            onCancel={() => setAdding(false)}
            onDone={(saved) => {
              setAdding(false)
              goTo(recipePath(householdId, saved.id))
            }}
          />
        </Sheet>
      )}
    </main>
  )
}

function TagFilter({ householdId, tag, onTag }: { householdId: string; tag: string; onTag: (t: string) => void }) {
  const q = useQuery(tagsQuery(householdId))
  // Suggestions only: if they fail, the book still works without the filter.
  if (!q.data?.length) return null
  return (
    <div role="group" aria-label="Filtrar por etiqueta" className="flex flex-wrap gap-2">
      <button type="button" aria-pressed={tag === ''} onClick={() => onTag('')} className={chipCls}>Todas</button>
      {q.data.map((t) => (
        <button key={t} type="button" aria-pressed={tag === t} onClick={() => onTag(tag === t ? '' : t)} className={chipCls}>
          {t}
        </button>
      ))}
    </div>
  )
}

type ListProps = { householdId: string; search: string; tag: string; onAdd: () => void; onClear: () => void }

function RecipeList({ householdId, search, tag, onAdd, onClear }: ListProps) {
  const term = useDebounced(search)
  const q = useInfiniteQuery(recipesQuery(householdId, term, tag))

  if (q.isPending) return <Skeleton label="Cargando recetas…" />
  if (q.isError) return <ErrorState message={mealsErrorMessage(q.error, { hub: true })} onRetry={() => void q.refetch()} />
  const recipes = q.data.pages.flatMap((p) => p.items)
  if (!recipes.length) {
    return term.trim() || tag ? (
      <EmptyState icon="🔎" title="No hay recetas que coincidan" action={<Button variant="secondary" onClick={onClear}>Quitar filtros</Button>}>
        Prueba con otra palabra o con otra etiqueta.
      </EmptyState>
    ) : (
      <EmptyState icon="📖" title="Aún no hay recetas" action={<Button onClick={onAdd}>Crear la primera</Button>}>
        Apunta las recetas de la casa: ingredientes, pasos y para cuántos.
      </EmptyState>
    )
  }
  return (
    <section className="flex flex-col gap-2">
      <ul aria-label="Recetas" className="flex flex-col gap-2">
        {recipes.map((r) => (
          <li key={r.id}>
            <MealsLink
              href={recipePath(householdId, r.id)}
              className="flex min-h-11 flex-col gap-0.5 rounded-2xl border border-slate-200 bg-white p-3 outline-none focus-visible:ring-2 focus-visible:ring-brand-600 active:bg-slate-50"
            >
              <span className="break-words font-semibold text-slate-900">{r.title}</span>
              <span className="text-sm text-slate-600">{recipeMeta(r)}</span>
              {r.tags.length > 0 && <span className="text-sm text-brand-700">{r.tags.map((t) => `#${t}`).join(' ')}</span>}
            </MealsLink>
          </li>
        ))}
      </ul>
      {q.hasNextPage && (
        <Button variant="secondary" disabled={q.isFetchingNextPage} onClick={() => void q.fetchNextPage()}>
          {q.isFetchingNextPage ? 'Cargando…' : 'Cargar más'}
        </Button>
      )}
    </section>
  )
}
