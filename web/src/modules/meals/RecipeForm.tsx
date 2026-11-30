import { useState, type FormEvent, type KeyboardEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { Field } from '../../ui/form'
import {
  MAX_INGREDIENT, MAX_INGREDIENTS, MAX_MINUTES, MAX_SERVINGS, MAX_STEP, MAX_STEPS, MAX_TAG, MAX_TAGS, MAX_TITLE, MAX_URL, mealsErrorMessage,
  tagsQuery, type Recipe,
} from './api'
import { addTag, ingredientInputs, isWebUrl, normalizeTag, RECIPE_GONE, useSaveRecipe } from './hooks'
import { TextArea } from './parts'

type Props = { householdId: string; recipe: Recipe | null; onDone: (saved: Recipe) => void; onCancel: () => void }

type Problems = Partial<Record<'title' | 'servings' | 'minutes' | 'ingredients' | 'steps' | 'url', string>>

const smallBtn =
  'flex min-h-11 items-center rounded-xl px-3 font-semibold text-brand-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600 active:bg-slate-100'

/**
 * New recipe or edit one: title, servings, time, ingredients (one per line as
 * written by hand, D2), steps, tags with the household's suggestions (D9) and
 * an optional source link that is never fetched. Errors inline.
 */
export function RecipeForm({ householdId, recipe, onDone, onCancel }: Props) {
  const save = useSaveRecipe(householdId, recipe)
  const [title, setTitle] = useState(recipe?.title ?? '')
  const [servings, setServings] = useState(String(recipe?.servings ?? 4))
  const [minutes, setMinutes] = useState(recipe?.total_minutes ? String(recipe.total_minutes) : '')
  const [ingredients, setIngredients] = useState((recipe?.ingredients ?? []).map((i) => i.text).join('\n'))
  const [steps, setSteps] = useState<string[]>(recipe?.steps.length ? recipe.steps : [''])
  const [tags, setTags] = useState<string[]>(recipe?.tags ?? [])
  const [newTag, setNewTag] = useState('')
  const [url, setUrl] = useState(recipe?.source_url ?? '')
  const [problems, setProblems] = useState<Problems>({})
  const [said, setSaid] = useState('')

  const error = save.error ? mealsErrorMessage(save.error, { notFound: RECIPE_GONE }) : null

  function putTag(t: string) {
    const next = addTag(tags, t)
    if (next !== tags) setSaid(`Etiqueta «${normalizeTag(t)}» añadida.`)
    setTags(next)
    setNewTag('')
  }

  function tagKey(e: KeyboardEvent<HTMLInputElement>) {
    if (e.key !== 'Enter') return
    e.preventDefault()
    putTag(newTag)
  }

  function setStep(i: number, value: string) {
    setSteps(steps.map((s, j) => (j === i ? value : s)))
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    const found: Problems = {}
    const name = title.trim()
    const n = Number(servings)
    const time = minutes.trim() === '' ? null : Number(minutes)
    const lines = ingredientInputs(ingredients, recipe?.ingredients ?? [])
    const kept = steps.map((s) => s.trim()).filter(Boolean)
    const link = url.trim()
    if (!name) found.title = 'Escribe el título.'
    if (!Number.isInteger(n) || n < 1 || n > MAX_SERVINGS) found.servings = `Las raciones van de 1 a ${MAX_SERVINGS}.`
    if (time !== null && (!Number.isInteger(time) || time < 0 || time > MAX_MINUTES)) found.minutes = `El tiempo va de 0 a ${MAX_MINUTES} minutos.`
    if (lines.length > MAX_INGREDIENTS) found.ingredients = `Como mucho ${MAX_INGREDIENTS} ingredientes.`
    else if (lines.some((l) => (typeof l === 'string' ? l : l.text).length > MAX_INGREDIENT)) found.ingredients = `Cada ingrediente admite hasta ${MAX_INGREDIENT} caracteres.`
    if (kept.length > MAX_STEPS) found.steps = `Como mucho ${MAX_STEPS} pasos.`
    if (link && !isWebUrl(link)) found.url = 'El enlace debe empezar por http:// o https://.'
    setProblems(found)
    if (Object.keys(found).length) return
    const draft = { title: name, servings: n, total_minutes: time, ingredients: lines, steps: kept, tags, source_url: link }
    save.mutate(draft, { onSuccess: (saved) => onDone(saved) })
  }

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <Field label="Título" value={title} onChange={(e) => setTitle(e.target.value)} maxLength={MAX_TITLE} placeholder="Lentejas con chorizo" autoFocus error={problems.title} />
      <div className="grid grid-cols-2 gap-2">
        <Field label="Raciones" type="number" inputMode="numeric" min={1} max={MAX_SERVINGS} value={servings} onChange={(e) => setServings(e.target.value)} error={problems.servings} />
        <Field label="Tiempo total (minutos, opcional)" type="number" inputMode="numeric" min={0} max={MAX_MINUTES} value={minutes} onChange={(e) => setMinutes(e.target.value)} error={problems.minutes} />
      </div>
      <TextArea
        label="Ingredientes (uno por línea)"
        value={ingredients}
        onChange={(e) => setIngredients(e.target.value)}
        rows={6}
        placeholder={'200 g de lentejas\n1 cebolla\nsal al gusto'}
        hint="Escríbelos como en un papel: la cantidad y la unidad se entienden solas para escalar y para la compra."
        error={problems.ingredients}
      />

      <fieldset className="flex flex-col gap-2">
        <legend className="mb-1.5 font-medium text-slate-800">Pasos</legend>
        {steps.map((s, i) => (
          <div key={i} className="flex items-start gap-1">
            <div className="min-w-0 flex-1">
              <TextArea label={`Paso ${i + 1}`} value={s} onChange={(e) => setStep(i, e.target.value)} maxLength={MAX_STEP} rows={2} />
            </div>
            {steps.length > 1 && (
              <button
                type="button"
                aria-label={`Quitar paso ${i + 1}`}
                onClick={() => setSteps(steps.filter((_, j) => j !== i))}
                className="mt-8 flex size-11 shrink-0 items-center justify-center rounded-full text-slate-600 outline-none focus-visible:ring-2 focus-visible:ring-brand-600 active:bg-slate-100"
              >
                <span aria-hidden="true">✕</span>
              </button>
            )}
          </div>
        ))}
        {steps.length < MAX_STEPS && (
          <button type="button" className={`${smallBtn} self-start`} onClick={() => setSteps([...steps, ''])}>Añadir paso</button>
        )}
        {problems.steps && <p role="alert" className="text-sm font-medium text-red-700">{problems.steps}</p>}
      </fieldset>

      <TagsField householdId={householdId} tags={tags} newTag={newTag} onNewTag={setNewTag} onKey={tagKey} onAdd={putTag}
        onRemove={(t) => {
          setTags(tags.filter((x) => x !== t))
          setSaid(`Etiqueta «${t}» quitada.`)
        }}
      />

      <Field
        label="Enlace de origen (opcional)"
        type="url"
        inputMode="url"
        value={url}
        onChange={(e) => setUrl(e.target.value)}
        maxLength={MAX_URL}
        placeholder="https://…"
        hint="Solo para recordar de dónde salió; no se descarga nada."
        error={problems.url}
      />

      <p role="status" aria-live="polite" className="sr-only">{said}</p>
      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      <div className="flex flex-col gap-2">
        <Button type="submit" disabled={save.isPending}>{save.isPending ? 'Guardando…' : 'Guardar'}</Button>
        <Button variant="ghost" onClick={onCancel}>Cancelar</Button>
      </div>
    </form>
  )
}

type TagsProps = {
  householdId: string
  tags: string[]
  newTag: string
  onNewTag: (t: string) => void
  onKey: (e: KeyboardEvent<HTMLInputElement>) => void
  onAdd: (t: string) => void
  onRemove: (t: string) => void
}

function TagsField({ householdId, tags, newTag, onNewTag, onKey, onAdd, onRemove }: TagsProps) {
  const q = useQuery(tagsQuery(householdId))
  const typed = normalizeTag(newTag)
  const full = tags.length >= MAX_TAGS
  const suggestions = (q.data ?? []).filter((t) => !tags.includes(t) && (!typed || t.startsWith(typed))).slice(0, 8)

  return (
    <fieldset className="flex flex-col gap-2">
      <legend className="mb-1.5 font-medium text-slate-800">{`Etiquetas (hasta ${MAX_TAGS})`}</legend>
      {tags.length > 0 && (
        <ul aria-label="Etiquetas de la receta" className="flex flex-wrap gap-2">
          {tags.map((t) => (
            <li key={t}>
              <button
                type="button"
                aria-label={`Quitar etiqueta ${t}`}
                onClick={() => onRemove(t)}
                className="flex min-h-11 items-center gap-1 rounded-full bg-teal-50 px-3 font-medium text-brand-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600"
              >
                {t} <span aria-hidden="true">✕</span>
              </button>
            </li>
          ))}
        </ul>
      )}
      {!full && (
        <>
          <div className="flex items-end gap-2">
            <div className="min-w-0 flex-1">
              <Field label="Nueva etiqueta" value={newTag} onChange={(e) => onNewTag(e.target.value)} onKeyDown={onKey} maxLength={MAX_TAG} placeholder="rápida, horno…" autoComplete="off" />
            </div>
            <Button variant="secondary" disabled={!typed} onClick={() => onAdd(newTag)}>Añadir</Button>
          </div>
          {suggestions.length > 0 && (
            <div role="group" aria-label="Sugerencias" className="flex flex-wrap gap-2">
              {suggestions.map((t) => (
                <button
                  key={t}
                  type="button"
                  aria-label={`Añadir etiqueta ${t}`}
                  onClick={() => onAdd(t)}
                  className="flex min-h-11 items-center rounded-full border border-dashed border-slate-300 px-3 text-slate-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600"
                >
                  {`+ ${t}`}
                </button>
              ))}
            </div>
          )}
        </>
      )}
    </fieldset>
  )
}
