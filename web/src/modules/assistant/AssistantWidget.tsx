import { useId, useState, type FormEvent } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { Button } from '../../ui/Button'
import type { WidgetProps } from '../contract'
import { ASSISTANT_ID, MAX_TEXT } from './api'
import { handOff } from './cards'

/**
 * Panel card «Apunta algo…»: takes the sentence to the assistant page in
 * memory (never in the URL, which a full page load would send to the
 * server logs, nor in any storage). It does not ask the engine anything.
 */
export function AssistantWidget({ householdId }: WidgetProps) {
  const [text, setText] = useState('')
  const navigate = useNavigate()
  const id = useId()

  const submit = (e: FormEvent) => {
    e.preventDefault()
    handOff(householdId, text.trim())
    void navigate({ to: '/h/$householdId/$moduleId', params: { householdId, moduleId: ASSISTANT_ID } })
  }

  return (
    <form onSubmit={submit} className="flex flex-col gap-2">
      <label htmlFor={id} className="font-medium text-slate-800">Apunta algo…</label>
      <input id={id} value={text} maxLength={MAX_TEXT} autoComplete="off" placeholder="compra leche, el martes dentista…"
        onChange={(e) => setText(e.target.value)}
        className="min-h-11 rounded-xl border border-slate-300 bg-white px-3 text-base outline-none focus-visible:ring-2 focus-visible:ring-brand-600" />
      <Button type="submit">Apuntar</Button>
    </form>
  )
}
