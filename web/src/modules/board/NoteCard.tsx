import { useState } from 'react'
import { Avatar } from '../../ui/Avatar'
import { Button } from '../../ui/Button'
import { Sheet } from '../../ui/Sheet'
import { formatDateTime, toIsoUtc, useHousehold, usePerson } from '../contract'
import { colorOf, noteErrorMessage, type Note } from './api'
import { useDeleteNote, useNotePermissions, usePinNote } from './hooks'

type Props = { householdId: string; note: Note; onEdit: (note: Note) => void }

/** One note of the board with its actions (pin for everyone, edit/delete when allowed). */
export function NoteCard({ householdId, note, onEdit }: Props) {
  const timezone = useHousehold(householdId)?.timezone ?? 'UTC'
  const who = usePerson(householdId)(note.author, note.expand?.author?.name)
  const { canEdit, canDelete } = useNotePermissions(householdId)
  const pin = usePinNote(householdId, note)
  const [confirming, setConfirming] = useState(false)
  const error = pin.error ? noteErrorMessage(pin.error) : null

  return (
    <li className={`flex flex-col gap-3 rounded-2xl border p-4 ${colorOf(note.color).card}`}>
      {note.pinned && (
        <p className="self-start rounded-full bg-white/80 px-2 text-sm font-semibold text-slate-800">
          <span aria-hidden="true">📌 </span>Fijada
        </p>
      )}
      <p className="whitespace-pre-wrap break-words text-lg text-slate-900">{note.text}</p>
      <div className="flex items-center gap-2 text-sm text-slate-700">
        <Avatar name={who.name} color={who.color} size="sm" />
        <span className="min-w-0 truncate font-medium">{who.name}</span>
        <span aria-hidden="true">·</span>
        <time dateTime={toIsoUtc(note.created)}>{formatDateTime(note.created, timezone)}</time>
      </div>
      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      <div className="flex flex-wrap gap-2">
        <Button variant="secondary" onClick={() => pin.mutate()} disabled={pin.isPending} className="px-3">
          {note.pinned ? 'Desfijar' : 'Fijar'}
        </Button>
        {canEdit(note) && (
          <Button variant="secondary" onClick={() => onEdit(note)} className="px-3">Editar</Button>
        )}
        {canDelete(note) && (
          <Button variant="secondary" onClick={() => setConfirming(true)} className="px-3">Borrar</Button>
        )}
      </div>
      {confirming && <DeleteSheet householdId={householdId} note={note} onClose={() => setConfirming(false)} />}
    </li>
  )
}

function DeleteSheet({ householdId, note, onClose }: { householdId: string; note: Note; onClose: () => void }) {
  const remove = useDeleteNote(householdId, note)
  const error = remove.error ? noteErrorMessage(remove.error) : null
  return (
    <Sheet open onClose={onClose} title="¿Borrar esta nota?">
      <p>No se puede deshacer.</p>
      <p className="whitespace-pre-wrap break-words rounded-xl bg-slate-50 p-3 text-slate-700">{note.text}</p>
      {error && <p role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      <div className="flex gap-2">
        <Button variant="danger" onClick={() => remove.mutate(undefined, { onSuccess: onClose })} disabled={remove.isPending} className="flex-1">
          {remove.isPending ? 'Borrando…' : 'Sí, borrar'}
        </Button>
        <Button variant="secondary" onClick={onClose} disabled={remove.isPending}>Cancelar</Button>
      </div>
    </Sheet>
  )
}
