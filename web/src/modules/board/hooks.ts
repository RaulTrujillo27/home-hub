import { useMutation, useQueryClient } from '@tanstack/react-query'
import { activityKey, useMembership } from '../contract'
import { createNote, deleteNote, noteErrorMessage, notesKey, setPinned, updateNote, type Note, type NoteDraft } from './api'

const throwOnError = (err: Error) => noteErrorMessage(err) === null

/** What the current user may do with a note (the server has the final say). */
export function useNotePermissions(householdId: string) {
  const { userId, mine, isAdmin } = useMembership(householdId)
  return {
    userId,
    canEdit: (n: Note) => n.author === userId,
    canDelete: (n: Note) => n.author === userId || mine?.role === 'owner' || (isAdmin && !!mine),
  }
}

export function useSaveNote(householdId: string, note: Note | null) {
  const qc = useQueryClient()
  const { userId } = useMembership(householdId)
  return useMutation({
    mutationFn: (d: NoteDraft) => (note ? updateNote(note.id, d) : createNote(householdId, userId, d)),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: notesKey(householdId) })
      // Creating a note records "note_created" in the activity feed.
      if (!note) void qc.invalidateQueries({ queryKey: activityKey(householdId) })
    },
    throwOnError,
  })
}

export function usePinNote(householdId: string, note: Note) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => setPinned(note.id, !note.pinned),
    onSettled: () => qc.invalidateQueries({ queryKey: notesKey(householdId) }),
    throwOnError,
  })
}

export function useDeleteNote(householdId: string, note: Note) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => deleteNote(note.id),
    onSuccess: () => qc.invalidateQueries({ queryKey: notesKey(householdId) }),
    throwOnError,
  })
}
