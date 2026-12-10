import { useId, useRef, useState, type FormEvent } from 'react'
import { Button } from '../../ui/Button'
import type { NewItem } from './engine'
import { ItemDetailFields } from './ItemDetailFields'
import { draftFields, findPendingDuplicate, formatQuantity, isCategory, matchSuggestions, MAX_NAME, validateDraft, type Item, type ItemDraft, type Suggestion } from './model'

type Props = {
  items: Item[]
  listId: string
  suggestions: Suggestion[]
  online: boolean
  onAdd: (item: Omit<NewItem, 'list'>) => void
  /** D7: open the product already in the list (to change its quantity). */
  onOpen?: (item: Item) => void
  /** D8: forget a suggestion (needs connection). */
  onForget?: (s: Suggestion) => void
  label?: string
  /** Offer the folded "Más detalles" (quantity, unit, category, note). The panel widget does not. */
  details?: boolean
}

type Extra = Pick<ItemDraft, 'quantity' | 'unit' | 'category' | 'note'>
const NO_DETAILS: Extra = { quantity: '', unit: '', category: '', note: '' }

/**
 * "Añadir producto": suggestions of this household as you type (D8), a
 * notice when it is already pending in the list (D7: never merged), and the
 * product added on Enter. Works offline.
 */
export function AddItemForm({ items, listId, suggestions, online, onAdd, onOpen, onForget, label = 'Añadir producto', details = false }: Props) {
  const inputId = useId()
  const hintId = useId()
  const input = useRef<HTMLInputElement>(null)
  const [text, setText] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [expanded, setExpanded] = useState(false)
  const [extra, setExtra] = useState<Extra>(NO_DETAILS)
  const detailsId = useId()
  const matches = matchSuggestions(suggestions, text)
  const duplicate = findPendingDuplicate(items, listId, text)

  function add(item: Omit<NewItem, 'list'>) {
    onAdd(item)
    setText('')
    setExtra(NO_DETAILS)
    setError(null)
    input.current?.focus()
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    if (details && expanded) {
      const draft: ItemDraft = { name: text, ...extra, list: '' }
      const problem = validateDraft(draft)
      if (problem) return setError(problem)
      const { name, quantity, unit, category, note } = draftFields(draft)
      return add({ name, quantity, unit, category, note })
    }
    const name = text.trim()
    if (!name) return setError('Escribe el nombre del producto.')
    if (name.length > MAX_NAME) return setError(`El nombre admite hasta ${MAX_NAME} caracteres.`)
    add({ name })
  }

  function pick(s: Suggestion) {
    // Already pending: show the notice instead of adding a second one at once.
    if (findPendingDuplicate(items, listId, s.name)) return setText(s.name)
    add({ name: s.name, category: isCategory(s.category) ? s.category : '', unit: s.unit })
  }

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-2">
      <label htmlFor={inputId} className="sr-only">{label}</label>
      <div className="flex gap-2">
        <input
          ref={input}
          id={inputId}
          value={text}
          onChange={(e) => {
            setText(e.target.value)
            setError(null)
          }}
          placeholder={`${label}…`}
          autoComplete="off"
          enterKeyHint="done"
          maxLength={MAX_NAME}
          aria-invalid={error ? true : undefined}
          aria-describedby={error || duplicate ? hintId : undefined}
          className="min-h-11 min-w-0 flex-1 rounded-xl border border-slate-300 bg-white px-3 text-base outline-none focus-visible:ring-2 focus-visible:ring-brand-600"
        />
        <Button type="submit" className="px-4">Añadir</Button>
      </div>
      {details && (
        <>
          <Button
            variant="ghost"
            className="self-start px-3"
            aria-expanded={expanded}
            aria-controls={expanded ? detailsId : undefined}
            onClick={() => setExpanded((v) => !v)}
          >
            Más detalles
          </Button>
          {expanded && (
            <div id={detailsId} className="flex flex-col gap-3 rounded-xl border border-slate-200 bg-white p-3">
              <ItemDetailFields draft={extra} onChange={(patch) => setExtra((d) => ({ ...d, ...patch }))} />
            </div>
          )}
        </>
      )}
      {error && <p id={hintId} role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      {!error && duplicate && (
        <div id={hintId} role="status" className="flex flex-wrap items-center gap-2 rounded-xl border border-amber-300 bg-amber-50 p-2 text-sm text-amber-900">
          <span className="min-w-0 flex-1 break-words">
            {`Ya está en la lista: ${duplicate.name}${duplicate.quantity ? ` (${formatQuantity(duplicate.quantity, duplicate.unit)})` : ''}.`}
          </span>
          {onOpen && (
            <Button variant="secondary" className="px-3" onClick={() => onOpen(duplicate)}>Cambiar la cantidad</Button>
          )}
        </div>
      )}
      {!!matches.length && (
        <ul aria-label="Sugerencias" className="flex flex-col gap-1">
          {matches.map((s) => (
            <li key={s.id} className="flex items-center gap-1">
              <button
                type="button"
                onClick={() => pick(s)}
                aria-label={`Añadir ${s.name}`}
                className="flex min-h-11 min-w-0 flex-1 items-center rounded-xl border border-slate-200 bg-white px-3 text-left outline-none focus-visible:ring-2 focus-visible:ring-brand-600 active:bg-slate-100"
              >
                <span className="break-words">{s.name}</span>
              </button>
              {onForget && online && (
                <button
                  type="button"
                  onClick={() => onForget(s)}
                  aria-label={`Olvidar la sugerencia ${s.name}`}
                  className="flex size-11 shrink-0 items-center justify-center rounded-full text-slate-500 outline-none focus-visible:ring-2 focus-visible:ring-brand-600 active:bg-slate-100"
                >
                  <span aria-hidden="true">✕</span>
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
    </form>
  )
}
