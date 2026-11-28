import { queryOptions } from '@tanstack/react-query'
import { ClientResponseError, type RecordModel } from 'pocketbase'
import { pb } from '../../lib/pb'
import { expectedMessage, moduleKey } from '../contract'

export const BOARD_ID = 'board'
export const MAX_TEXT = 500

/** Closed palette (server select field); each color has a text label, never color alone. */
export const NOTE_COLORS = {
  yellow: { label: 'Amarillo', card: 'border-amber-200 bg-amber-50', swatch: 'bg-amber-300' },
  green: { label: 'Verde', card: 'border-emerald-200 bg-emerald-50', swatch: 'bg-emerald-400' },
  blue: { label: 'Azul', card: 'border-sky-200 bg-sky-50', swatch: 'bg-sky-400' },
  pink: { label: 'Rosa', card: 'border-pink-200 bg-pink-50', swatch: 'bg-pink-400' },
  purple: { label: 'Morado', card: 'border-violet-200 bg-violet-50', swatch: 'bg-violet-400' },
  gray: { label: 'Gris', card: 'border-slate-200 bg-slate-50', swatch: 'bg-slate-400' },
} as const

export type NoteColor = keyof typeof NOTE_COLORS
export const colorOf = (c: string) => NOTE_COLORS[(c in NOTE_COLORS ? c : 'yellow') as NoteColor]

export type Note = RecordModel & {
  household: string
  author: string
  text: string
  color: NoteColor
  pinned: boolean
  created: string
  updated: string
  expand?: { author?: RecordModel & { name?: string } }
}

export const notesKey = (householdId: string) => moduleKey(householdId, BOARD_ID, 'notes')

/** Pinned first, then newest. A household without the board active gets an empty list (D3). */
export const notesQuery = (householdId: string) =>
  queryOptions({
    queryKey: notesKey(householdId),
    queryFn: () =>
      pb.collection('board_notes').getFullList<Note>({
        filter: pb.filter('household = {:householdId}', { householdId }),
        sort: '-pinned,-created',
        expand: 'author',
        requestKey: null,
      }),
    retry: (count, err) => noteErrorMessage(err) === null && count < 1,
    throwOnError: (err) => noteErrorMessage(err) === null,
  })

/** The widget: every pinned note plus the 3 newest unpinned ones (the list is already sorted). */
export function widgetNotes(notes: Note[]): Note[] {
  return [...notes.filter((n) => n.pinned), ...notes.filter((n) => !n.pinned).slice(0, 3)]
}

export type NoteDraft = { text: string; color: NoteColor }

/** Spanish message for a draft that the server would reject, or null. */
export function validateDraft(d: NoteDraft): string | null {
  const text = d.text.trim()
  if (!text) return 'Escribe algo en la nota.'
  if (text.length > MAX_TEXT) return `La nota admite hasta ${MAX_TEXT} caracteres.`
  return null
}

/** The author is always the caller: the server rule requires it. */
export function createNote(householdId: string, authorId: string, d: NoteDraft) {
  return pb.collection('board_notes').create<Note>({ household: householdId, author: authorId, text: d.text.trim(), color: d.color })
}

/** Author only. */
export function updateNote(noteId: string, d: NoteDraft) {
  return pb.collection('board_notes').update<Note>(noteId, { text: d.text.trim(), color: d.color })
}

/** Any member; sends only `pinned` (anything else is rejected for non-authors). */
export function setPinned(noteId: string, pinned: boolean) {
  return pb.collection('board_notes').update<Note>(noteId, { pinned })
}

/** Author, owner or a platform admin who is a member. */
export function deleteNote(noteId: string) {
  return pb.collection('board_notes').delete(noteId)
}

/**
 * Spanish text for an expected board error, or null (unexpected → ErrorBoundary).
 * PocketBase answers 404 for "not found" and "not allowed" alike, and its own
 * validation messages are English, so they are mapped here.
 */
export function noteErrorMessage(err: unknown): string | null {
  if (!(err instanceof ClientResponseError)) return null
  if (err.status === 404) return 'Esta nota ya no existe o no tienes permiso para cambiarla.'
  if (err.status === 400) {
    const data = err.response?.data ?? {}
    if (data.text) return `El texto es obligatorio y admite hasta ${MAX_TEXT} caracteres.`
    if (data.color) return 'Elige un color de la lista.'
    return 'No se ha podido guardar la nota. Comprueba que el Tablón sigue activo e inténtalo de nuevo.'
  }
  return expectedMessage(err)
}
