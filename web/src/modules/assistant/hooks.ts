import { useCallback, useEffect, useRef, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { activityKey, moduleKey } from '../contract'
import {
  confirm, confirmFailure, OFFLINE, propose, proposeFailure, TARGETS,
  type Card, type ConfirmFailure, type Created, type ProposeFailure, type Unclear,
} from './api'
import { forConfirm, problem, toDrafts, type Draft } from './cards'

export type Phase =
  | { phase: 'idle' }
  | { phase: 'thinking'; startedAt: number }
  | { phase: 'proposal'; cards: Draft[]; unclear: Unclear[] }
  | { phase: 'nothing'; message: string; unclear: Unclear[] }
  | { phase: 'failed'; failure: Exclude<ProposeFailure, { kind: 'cancelled' } | { kind: 'unexpected' }> }
  | { phase: 'saved'; created: Created[] }

/** Seconds since `startedAt` while `on`, ticking once a second. */
export function useElapsed(startedAt: number | null): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (startedAt === null) return
    const t = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(t)
  }, [startedAt])
  return startedAt === null ? 0 : Math.max(0, Math.floor((now - startedAt) / 1000))
}

/**
 * The assistant flow of one household: propose (cancellable, one at a
 * time), edit or remove cards, save all of them at once. The sentence and
 * the cards live only in this state. Expected errors become phases or
 * inline messages; unexpected ones reach the ErrorBoundary.
 */
export function useAssistant(householdId: string, onSaved?: () => void) {
  const qc = useQueryClient()
  const [state, setState] = useState<Phase>({ phase: 'idle' })
  const [said, setSaid] = useState('')
  /** A save error: on one card (`key`) or for all of them. */
  const [saveError, setSaveError] = useState<{ key?: string; message: string } | null>(null)
  const savingKeys = useRef<string[]>([])
  const [unexpected, setUnexpected] = useState<unknown>(null)
  const abortRef = useRef<AbortController | null>(null)

  // Leaving the page cancels the inference on the server too.
  useEffect(() => () => abortRef.current?.abort(), [])

  const start = useCallback(
    async (text: string) => {
      abortRef.current?.abort()
      setSaveError(null)
      if (typeof navigator !== 'undefined' && navigator.onLine === false) {
        setState({ phase: 'failed', failure: { kind: 'offline', message: OFFLINE } })
        setSaid(OFFLINE)
        return
      }
      const ac = new AbortController()
      abortRef.current = ac
      setState({ phase: 'thinking', startedAt: Date.now() })
      setSaid('Pensando…')
      try {
        const p = await propose(householdId, text, ac.signal)
        if (ac.signal.aborted) return
        if (p.items.length === 0) {
          const message = `${p.message || 'No he entendido nada que apuntar'}.`
          setState({ phase: 'nothing', message, unclear: p.not_understood ?? [] })
          setSaid(message)
        } else {
          setState({ phase: 'proposal', cards: toDrafts(p.items), unclear: p.not_understood ?? [] })
          setSaid(p.items.length === 1 ? 'Hay 1 cosa para revisar.' : `Hay ${p.items.length} cosas para revisar.`)
        }
      } catch (err) {
        const f = proposeFailure(err)
        if (f.kind === 'cancelled') {
          if (abortRef.current === ac) {
            setState({ phase: 'idle' })
            setSaid('Cancelado. Tu texto sigue aquí.')
          }
          return
        }
        if (f.kind === 'unexpected') {
          setUnexpected(err)
          return
        }
        setState({ phase: 'failed', failure: f })
        setSaid(f.message)
      } finally {
        if (abortRef.current === ac) abortRef.current = null
      }
    },
    [householdId],
  )

  const cancel = useCallback(() => abortRef.current?.abort(), [])

  const setCards = useCallback((update: (cards: Draft[]) => Draft[]) => {
    setState((s) => (s.phase === 'proposal' ? { ...s, cards: update(s.cards) } : s))
  }, [])

  const updateCard = useCallback(
    (key: string, patch: Partial<Card>) => {
      setCards((cards) => cards.map((c) => (c.key === key ? { ...c, ...patch } : c)))
      setSaveError((e) => (e?.key === key ? null : e))
    },
    [setCards],
  )

  const removeCard = useCallback(
    (key: string, label: string) => {
      setCards((cards) => cards.filter((c) => c.key !== key))
      setSaveError(null)
      setSaid(`Quitado: ${label}.`)
    },
    [setCards],
  )

  const save = useMutation({
    mutationFn: (items: Card[]) => confirm(householdId, items),
    onSuccess: ({ created }) => {
      setState({ phase: 'saved', created })
      onSaved?.()
      setSaid(created.length === 1 ? 'Guardada 1 cosa.' : `Guardadas ${created.length} cosas.`)
      void qc.invalidateQueries({ queryKey: activityKey(householdId) })
      for (const id of TARGETS) void qc.invalidateQueries({ queryKey: moduleKey(householdId, id) })
    },
    onError: (err) => {
      const f: ConfirmFailure = confirmFailure(err)
      if (f === null) return setUnexpected(err)
      setSaveError({ key: f.index === undefined ? undefined : savingKeys.current[f.index], message: f.message })
      setSaid(f.index === undefined ? f.message : `Revisa la tarjeta ${f.index + 1}: ${f.message}`)
    },
  })

  /** Saves every card (all or nothing); a local problem marks its card without calling the server. */
  const saveAll = useCallback(() => {
    if (state.phase !== 'proposal' || state.cards.length === 0 || save.isPending) return
    const index = state.cards.findIndex((c) => problem(c) !== null)
    if (index >= 0) {
      const message = problem(state.cards[index]!)!
      setSaveError({ key: state.cards[index]!.key, message })
      setSaid(`Revisa la tarjeta ${index + 1}: ${message}`)
      return
    }
    setSaveError(null)
    savingKeys.current = state.cards.map((c) => c.key)
    save.mutate(state.cards.map(forConfirm))
  }, [state, save])

  const reset = useCallback(() => {
    abortRef.current?.abort()
    setState({ phase: 'idle' })
    setSaveError(null)
  }, [])

  // Unexpected errors (5xx, bugs) go to the ErrorBoundary.
  if (unexpected) throw unexpected

  return { state, said, start, cancel, updateCard, removeCard, saveAll, saving: save.isPending, saveError, reset }
}
