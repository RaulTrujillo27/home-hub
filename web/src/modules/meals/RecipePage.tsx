import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { EmptyState } from '../../ui/EmptyState'
import { ErrorState } from '../../ui/ErrorState'
import { Sheet } from '../../ui/Sheet'
import { Skeleton } from '../../ui/Skeleton'
import { useHouseholdId } from '../contract'
import { isStatus, MAX_SERVINGS, mealsErrorMessage, recipeQuery, recipeUsesQuery, type Recipe } from './api'
import { DishForm } from './DishForm'
import { isWebUrl, recipeMeta, servingsLabel, useDeleteRecipe } from './hooks'
import { MealsLink } from './links'
import { NoticeBar, type Notice } from './parts'
import { recipesPath, useGoTo, useRecipeId } from './paths'
import { RecipeForm } from './RecipeForm'
import { ingredientLine } from './scale'

const backCls =
  'flex min-h-11 items-center self-start rounded-xl px-2 font-semibold text-brand-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600'
const stepperCls =
  'flex min-h-11 min-w-11 items-center justify-center rounded-full border border-slate-300 bg-white text-2xl font-semibold text-slate-800 outline-none focus-visible:ring-2 focus-visible:ring-brand-600 active:bg-slate-100 disabled:opacity-40'

/** /h/$householdId/meals/recipes/$recipeId: a recipe with servings that scale at once (D3). */
export function RecipePage() {
  const householdId = useHouseholdId()
  const recipeId = useRecipeId()
  // Remount per household and recipe so the servings and open sheets never carry over.
  return <RecipeView key={`${householdId}/${recipeId}`} householdId={householdId} recipeId={recipeId} />
}

type Open = 'edit' | 'delete' | 'menu' | null

function RecipeView({ householdId, recipeId }: { householdId: string; recipeId: string }) {
  const q = useQuery(recipeQuery(householdId, recipeId))
  const [open, setOpen] = useState<Open>(null)
  const [notice, setNotice] = useState<Notice | null>(null)
  const back = <MealsLink href={recipesPath(householdId)} className={backCls}><span aria-hidden="true">‹&nbsp;</span>Recetas</MealsLink>

  if (q.isPending) return <main className="mx-auto flex max-w-md flex-col gap-4 px-4 py-6">{back}<Skeleton label="Cargando la receta…" /></main>
  if (q.isError) {
    return (
      <main className="mx-auto flex max-w-md flex-col gap-4 px-4 py-6">
        {back}
        {isStatus(q.error, 404) ? (
          <EmptyState icon="🍽️" title="Esta receta ya no existe" level={1}
            action={<MealsLink href={recipesPath(householdId)} className="flex min-h-11 items-center justify-center rounded-xl bg-brand-600 px-5 font-semibold text-white outline-none focus-visible:ring-2 focus-visible:ring-brand-600 focus-visible:ring-offset-2">Volver a las recetas</MealsLink>}>
            Puede que alguien de la casa la haya borrado.
          </EmptyState>
        ) : (
          <ErrorState message={mealsErrorMessage(q.error, { hub: true })} onRetry={() => void q.refetch()} />
        )}
      </main>
    )
  }
  const r = q.data
  const close = () => setOpen(null)

  return (
    <main className="mx-auto flex max-w-md flex-col gap-4 px-4 py-6 pb-24">
      {back}
      <div className="flex flex-col gap-1">
        <h1 className="break-words text-3xl font-bold tracking-tight">{r.title}</h1>
        <p className="text-slate-600">{recipeMeta(r)}</p>
        {r.tags.length > 0 && <p className="text-sm text-brand-700">{r.tags.map((t) => `#${t}`).join(' ')}</p>}
      </div>
      <div className="grid grid-cols-3 gap-2">
        <Button className="col-span-3" onClick={() => setOpen('menu')}>Añadir al menú</Button>
        <Button variant="secondary" className="col-span-2" onClick={() => setOpen('edit')}>Editar</Button>
        <Button variant="secondary" className="px-2 text-red-700" onClick={() => setOpen('delete')}>Borrar</Button>
      </div>
      <NoticeBar notice={notice} onDismiss={() => setNotice(null)} />
      <RecipeBody recipe={r} />

      {open === 'edit' && (
        <Sheet open onClose={close} title="Editar receta">
          <RecipeForm householdId={householdId} recipe={r} onCancel={close} onDone={() => { close(); setNotice({ text: 'Receta guardada.' }) }} />
        </Sheet>
      )}
      {open === 'menu' && (
        <Sheet open onClose={close} title="Añadir al menú">
          <DishForm householdId={householdId} dish={null} place={null} recipe={r} onCancel={close} onDone={(text) => { close(); setNotice({ text }) }} />
        </Sheet>
      )}
      {open === 'delete' && (
        <Sheet open onClose={close} title="Borrar receta">
          <ConfirmDelete householdId={householdId} recipe={r} onCancel={close} />
        </Sheet>
      )}
    </main>
  )
}

/** Servings selector (− / +, 1–50) and the scaled ingredients; steps and the original link. */
function RecipeBody({ recipe: r }: { recipe: Recipe }) {
  const [servings, setServings] = useState(r.servings || 1)
  const base = r.servings || 1
  const url = r.source_url && isWebUrl(r.source_url) ? r.source_url : ''

  return (
    <>
      <section aria-labelledby="meals-ingredients" className="flex flex-col gap-2">
        <div className="flex items-center justify-between gap-2">
          <h2 id="meals-ingredients" className="text-xl font-semibold">Ingredientes</h2>
          <div className="flex items-center gap-2">
            <button type="button" aria-label="Menos raciones" className={stepperCls} disabled={servings <= 1} onClick={() => setServings(servings - 1)}>
              <span aria-hidden="true">−</span>
            </button>
            <p role="status" aria-label="Raciones" aria-live="polite" className="min-w-24 text-center font-semibold">{servingsLabel(servings)}</p>
            <button type="button" aria-label="Más raciones" className={stepperCls} disabled={servings >= MAX_SERVINGS} onClick={() => setServings(servings + 1)}>
              <span aria-hidden="true">+</span>
            </button>
          </div>
        </div>
        {servings !== base && <p className="text-sm text-slate-600">{`Cantidades para ${servingsLabel(servings)} (la receta es para ${base}).`}</p>}
        {r.ingredients.length ? (
          <ul aria-label="Ingredientes" className="flex flex-col divide-y divide-slate-100 rounded-2xl border border-slate-200 bg-white px-3">
            {r.ingredients.map((i, n) => <li key={n} className="break-words py-2">{ingredientLine(i, base, servings)}</li>)}
          </ul>
        ) : (
          <p className="text-slate-600">Esta receta no tiene ingredientes apuntados.</p>
        )}
      </section>
      <section aria-labelledby="meals-steps" className="flex flex-col gap-2">
        <h2 id="meals-steps" className="text-xl font-semibold">Pasos</h2>
        {r.steps.length ? (
          <ol aria-label="Pasos" className="flex list-decimal flex-col gap-3 pl-6">
            {r.steps.map((s, n) => <li key={n} className="whitespace-pre-line break-words">{s}</li>)}
          </ol>
        ) : (
          <p className="text-slate-600">Esta receta no tiene pasos apuntados.</p>
        )}
      </section>
      {url && (
        <a href={url} target="_blank" rel="noopener noreferrer" className="flex min-h-11 items-center self-start rounded-xl px-2 font-semibold text-brand-700 underline outline-none focus-visible:ring-2 focus-visible:ring-brand-600">
          Ver original<span className="sr-only"> (se abre en otra pestaña)</span>
        </a>
      )}
    </>
  )
}

/** D14: says how many dishes use it; they stay in the menu as text with its title. */
function ConfirmDelete({ householdId, recipe, onCancel }: { householdId: string; recipe: Recipe; onCancel: () => void }) {
  const uses = useQuery(recipeUsesQuery(householdId, recipe.id))
  const remove = useDeleteRecipe(householdId)
  const goTo = useGoTo()
  const gone = () => goTo(recipesPath(householdId), true)
  const error = remove.error && !isStatus(remove.error, 404) ? mealsErrorMessage(remove.error) : null

  function confirm() {
    remove.mutate(recipe.id, {
      onSuccess: gone,
      // Someone else deleted it first: same outcome.
      onError: (err) => {
        if (isStatus(err, 404)) gone()
      },
    })
  }

  return (
    <div className="flex flex-col gap-4">
      <p className="text-slate-800">{`¿Borrar «${recipe.title}»? No se puede deshacer.`}</p>
      {uses.isPending && <p role="status" className="text-slate-600">Comprobando el menú…</p>}
      {uses.isError && <p role="alert" className="text-sm font-medium text-red-700">{mealsErrorMessage(uses.error, { hub: true })}</p>}
      {uses.isSuccess && (
        <p className="text-slate-700">
          {uses.data === 0
            ? 'No se usa en el menú.'
            : `Se usa en ${uses.data === 1 ? '1 plato' : `${uses.data} platos`} del menú: se quedarán como texto con su título y no aportarán ingredientes a la compra.`}
        </p>
      )}
      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      <div className="flex flex-col gap-2">
        <Button variant="danger" disabled={remove.isPending} onClick={confirm}>{remove.isPending ? 'Borrando…' : 'Borrar receta'}</Button>
        <Button variant="ghost" onClick={onCancel}>Cancelar</Button>
      </div>
    </div>
  )
}
