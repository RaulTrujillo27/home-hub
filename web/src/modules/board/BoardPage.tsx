import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button } from '../../ui/Button'
import { EmptyState } from '../../ui/EmptyState'
import { ErrorState } from '../../ui/ErrorState'
import { Sheet } from '../../ui/Sheet'
import { Skeleton } from '../../ui/Skeleton'
import { useHouseholdId, useMembership } from '../contract'
import { noteErrorMessage, notesQuery, type Note } from './api'
import { NoteCard } from './NoteCard'
import { NoteForm } from './NoteForm'

type Editing = { note: Note | null } | null

/** /h/$householdId/board: the household's notes, pinned first. */
export function BoardPage() {
  const householdId = useHouseholdId()
  const q = useQuery(notesQuery(householdId))
  // Nicknames, colors and permissions come from the memberships: wait for them (a failure falls back to names).
  const { members } = useMembership(householdId)
  const [editing, setEditing] = useState<Editing>(null)
  const create = () => setEditing({ note: null })
  const loading = q.isPending || (q.isSuccess && members.isPending)

  return (
    <main className="mx-auto flex max-w-md flex-col gap-4 px-4 py-6">
      <div className="flex items-center justify-between gap-2">
        <h1 className="text-3xl font-bold tracking-tight">Tablón</h1>
        <Button onClick={create}>Nueva nota</Button>
      </div>
      {loading && <Skeleton label="Cargando notas…" />}
      {q.isError && <ErrorState message={noteErrorMessage(q.error)} onRetry={() => void q.refetch()} />}
      {!loading && q.data?.length === 0 && (
        <EmptyState icon="📝" title="Aún no hay notas">
          Deja aquí avisos para toda la casa: «Hay pan en el congelador», «El viernes viene el fontanero»…
        </EmptyState>
      )}
      {!loading && !!q.data?.length && (
        <ul className="flex flex-col gap-3">
          {q.data.map((n) => (
            <NoteCard key={n.id} householdId={householdId} note={n} onEdit={(note) => setEditing({ note })} />
          ))}
        </ul>
      )}
      {editing && (
        <Sheet open onClose={() => setEditing(null)} title={editing.note ? 'Editar nota' : 'Nueva nota'}>
          <NoteForm householdId={householdId} note={editing.note} onDone={() => setEditing(null)} />
        </Sheet>
      )}
    </main>
  )
}
