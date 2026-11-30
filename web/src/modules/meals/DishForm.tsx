import { useState, type FormEvent } from 'react'
import { useInfiniteQuery } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { Field, Select } from '../../ui/form'
import { MAX_DISH_TEXT, MAX_SERVINGS, mealsErrorMessage, recipesQuery, type Dish, type Recipe, type Slot } from './api'
import { dayLabel, isDay, todayIn } from './days'
import { DISH_GONE, recipeMeta, slotName, SLOTS, useDebounced, useDeleteDish, useHouseholdZone, useSaveDish } from './hooks'

type Picked = Pick<Recipe, 'id' | 'title' | 'servings'> & { total_minutes?: number }

type Props = {
  householdId: string
  /** The dish to edit; null to add one. */
  dish: Dish | null
  /** Day and slot chosen in the menu; null = ask for them (adding from a recipe). */
  place: { day: string; slot: Slot } | null
  /** Fixed recipe ("Añadir al menú" from a recipe). */
  recipe?: Picked
  onDone: (said: string) => void
  onCancel: () => void
}

type Mode = 'recipe' | 'text'
type Problems = Partial<Record<'recipe' | 'text' | 'servings' | 'day', string>>

const optionCls =
  'flex min-h-11 cursor-pointer items-center gap-3 rounded-xl border border-slate-200 bg-white p-2 has-[:checked]:border-brand-600 has-[:checked]:bg-teal-50 has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-brand-600'

/** "Añadir plato" / "Editar plato" (D7): a recipe with servings, or a free text ("Sobras"). Errors inline. */
export function DishForm({ householdId, dish, place, recipe, onDone, onCancel }: Props) {
  const timeZone = useHouseholdZone(householdId)
  const save = useSaveDish(householdId, dish)
  const remove = useDeleteDish(householdId)
  const fromDish: Picked | null = dish?.recipe && dish.expand?.recipe ? dish.expand.recipe : null

  const [mode, setMode] = useState<Mode>(recipe || !dish || dish.recipe ? 'recipe' : 'text')
  const [picked, setPicked] = useState<Picked | null>(recipe ?? fromDish)
  const [text, setText] = useState(dish && !dish.recipe ? dish.text : '')
  const [servings, setServings] = useState(() => {
    if (dish) return dish.servings ? String(dish.servings) : ''
    return recipe ? String(recipe.servings) : ''
  })
  const [day, setDay] = useState(place?.day ?? todayIn(timeZone))
  const [slot, setSlot] = useState<Slot>(place?.slot ?? 'lunch')
  const [problems, setProblems] = useState<Problems>({})

  const failure = save.error ?? remove.error
  const error = failure ? mealsErrorMessage(failure, { notFound: DISH_GONE }) : null

  function pick(r: Picked) {
    setPicked(r)
    setServings(String(r.servings))
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    const found: Problems = {}
    const n = servings.trim() === '' ? 0 : Number(servings)
    const name = text.trim()
    if (mode === 'recipe') {
      if (!picked) found.recipe = 'Elige una receta.'
      if (!Number.isInteger(n) || n < 1 || n > MAX_SERVINGS) found.servings = `Las raciones van de 1 a ${MAX_SERVINGS}.`
    } else {
      if (!name) found.text = 'Escribe el plato.'
      if (!Number.isInteger(n) || n < 0 || n > MAX_SERVINGS) found.servings = `Las raciones van de 0 a ${MAX_SERVINGS}.`
    }
    if (!place && !isDay(day)) found.day = 'Elige un día.'
    setProblems(found)
    if (Object.keys(found).length) return
    const draft = mode === 'recipe' ? { recipe: picked!.id, text: '', servings: n } : { recipe: '', text: name, servings: n }
    save.mutate({ day, slot, draft }, { onSuccess: () => onDone(dish ? 'Plato guardado.' : 'Plato añadido.') })
  }

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      {place && <p className="font-semibold text-slate-700">{`${slotName(place.slot)} del ${dayLabel(place.day)}`}</p>}
      {!place && (
        <>
          <Field label="Día" type="date" value={day} onChange={(e) => setDay(e.target.value)} error={problems.day} />
          <Select label="Comida o cena" value={slot} onChange={(e) => setSlot(e.target.value as Slot)}>
            {SLOTS.map(([id, label]) => <option key={id} value={id}>{label}</option>)}
          </Select>
        </>
      )}

      {recipe ? (
        <p className="text-slate-800">
          <span className="font-medium">Receta: </span>
          {recipe.title}
        </p>
      ) : (
        <fieldset className="flex flex-col gap-1.5">
          <legend className="mb-1.5 font-medium text-slate-800">Qué se come</legend>
          <div className="grid grid-cols-2 gap-1.5">
            {([['recipe', 'Una receta'], ['text', 'Texto libre']] as const).map(([id, label]) => (
              <label key={id} className={`${optionCls} justify-center font-medium`}>
                <input type="radio" name="dish-mode" className="sr-only" checked={mode === id} onChange={() => setMode(id)} aria-label={label} />
                <span aria-hidden="true">{label}</span>
              </label>
            ))}
          </div>
        </fieldset>
      )}

      {mode === 'recipe' && !recipe && (
        <RecipePicker householdId={householdId} picked={picked} onPick={pick} error={problems.recipe} />
      )}
      {mode === 'text' && (
        <Field
          label="Plato"
          value={text}
          onChange={(e) => setText(e.target.value)}
          maxLength={MAX_DISH_TEXT}
          placeholder="Sobras, Cena fuera…"
          autoFocus={!!dish}
          error={problems.text}
        />
      )}
      <Field
        label="Raciones"
        type="number"
        inputMode="numeric"
        min={mode === 'recipe' ? 1 : 0}
        max={MAX_SERVINGS}
        value={servings}
        onChange={(e) => setServings(e.target.value)}
        hint={mode === 'recipe' ? 'La compra se calcula para estas raciones.' : 'Opcional.'}
        error={problems.servings}
      />

      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      <div className="flex flex-col gap-2">
        <Button type="submit" disabled={save.isPending || remove.isPending}>{save.isPending ? 'Guardando…' : 'Guardar'}</Button>
        {dish && (
          <Button
            variant="secondary"
            className="text-red-700"
            disabled={save.isPending || remove.isPending}
            onClick={() => remove.mutate(dish.id, { onSuccess: () => onDone('Plato quitado del menú.') })}
          >
            Quitar del menú
          </Button>
        )}
        <Button variant="ghost" onClick={onCancel}>Cancelar</Button>
      </div>
    </form>
  )
}

type PickerProps = { householdId: string; picked: Picked | null; onPick: (r: Picked) => void; error?: string }

/** Search the recipe book and choose one (the chosen one stays first). */
function RecipePicker({ householdId, picked, onPick, error }: PickerProps) {
  const [search, setSearch] = useState('')
  const term = useDebounced(search)
  const q = useInfiniteQuery(recipesQuery(householdId, term, ''))
  const found = q.data?.pages.flatMap((p) => p.items) ?? []
  const options = picked && !found.some((r) => r.id === picked.id) ? [picked, ...found] : found

  return (
    <div className="flex flex-col gap-2">
      <Field label="Buscar receta" type="search" value={search} onChange={(e) => setSearch(e.target.value)} autoComplete="off" />
      <fieldset className="flex flex-col gap-1.5" aria-describedby={error ? 'dish-recipe-error' : undefined}>
        <legend className="sr-only">Receta</legend>
        {q.isPending && <p role="status" className="text-slate-600">Buscando recetas…</p>}
        {q.isError && <p role="alert" className="text-sm font-medium text-red-700">{mealsErrorMessage(q.error, { hub: true })}</p>}
        {q.isSuccess && !options.length && (
          <p className="text-slate-600">{term.trim() ? 'No hay recetas que coincidan.' : 'Aún no hay recetas: escribe el plato como texto libre.'}</p>
        )}
        <div className="flex max-h-64 flex-col gap-1.5 overflow-y-auto">
          {options.map((r) => (
            <label key={r.id} className={optionCls}>
              <input type="radio" name="dish-recipe" className="size-5 accent-brand-600" checked={picked?.id === r.id} onChange={() => onPick(r)} />
              <span className="flex min-w-0 flex-col">
                <span className="break-words font-semibold">{r.title}</span>
                {r.total_minutes !== undefined && <span className="text-sm text-slate-600">{recipeMeta({ total_minutes: r.total_minutes, servings: r.servings })}</span>}
              </span>
            </label>
          ))}
        </div>
      </fieldset>
      {error && <p id="dish-recipe-error" role="alert" className="text-sm font-medium text-red-700">{error}</p>}
    </div>
  )
}
