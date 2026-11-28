import { useId, useState, type FormEvent } from 'react'
import { Button } from '../../ui/Button'
import { MAX_TEXT, NOTE_COLORS, noteErrorMessage, validateDraft, type Note, type NoteColor, type NoteDraft } from './api'
import { useSaveNote } from './hooks'

type Props = { householdId: string; note: Note | null; onDone: () => void }

/** Create (note = null) or edit a note: text and color. Errors inline. */
export function NoteForm({ householdId, note, onDone }: Props) {
  const textId = useId()
  const hintId = useId()
  const errorId = useId()
  const [draft, setDraft] = useState<NoteDraft>({ text: note?.text ?? '', color: note?.color ?? 'yellow' })
  const [invalid, setInvalid] = useState<string | null>(null)
  const save = useSaveNote(householdId, note)
  const error = invalid ?? (save.error ? noteErrorMessage(save.error) : null)

  function submit(e: FormEvent) {
    e.preventDefault()
    const problem = validateDraft(draft)
    setInvalid(problem)
    if (!problem) save.mutate(draft, { onSuccess: onDone })
  }

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <div className="flex flex-col gap-1.5">
        <label htmlFor={textId} className="font-medium text-slate-800">Texto de la nota</label>
        <textarea
          id={textId}
          value={draft.text}
          onChange={(e) => setDraft({ ...draft, text: e.target.value })}
          maxLength={MAX_TEXT}
          rows={4}
          autoFocus
          aria-invalid={error ? true : undefined}
          aria-describedby={[hintId, error ? errorId : ''].filter(Boolean).join(' ')}
          className="min-h-28 rounded-xl border border-slate-300 bg-white p-3 text-base outline-none focus-visible:ring-2 focus-visible:ring-brand-600"
        />
        <p id={hintId} className="text-sm text-slate-600">{`${draft.text.length}/${MAX_TEXT} caracteres`}</p>
      </div>
      <fieldset className="flex flex-col gap-2">
        <legend className="mb-1.5 font-medium text-slate-800">Color</legend>
        <div className="grid grid-cols-2 gap-2">
          {(Object.entries(NOTE_COLORS) as [NoteColor, (typeof NOTE_COLORS)[NoteColor]][]).map(([value, c]) => (
            <label
              key={value}
              className="flex min-h-11 items-center gap-2 rounded-xl border border-slate-300 px-3 has-[:checked]:border-brand-600 has-[:checked]:ring-2 has-[:checked]:ring-brand-600 has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-brand-600"
            >
              <input
                type="radio"
                name="note-color"
                value={value}
                checked={draft.color === value}
                onChange={() => setDraft({ ...draft, color: value })}
                className="size-4 accent-brand-600"
              />
              <span aria-hidden="true" className={`size-5 rounded-full ${c.swatch}`} />
              {c.label}
            </label>
          ))}
        </div>
      </fieldset>
      {error && <p id={errorId} role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      <div className="flex gap-2">
        <Button type="submit" disabled={save.isPending} className="flex-1">
          {save.isPending ? 'Guardando…' : note ? 'Guardar cambios' : 'Publicar'}
        </Button>
        <Button variant="secondary" onClick={onDone} disabled={save.isPending}>Cancelar</Button>
      </div>
    </form>
  )
}
