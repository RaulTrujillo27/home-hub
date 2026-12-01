import { useState } from 'react'
import { Sheet } from '../../ui/Sheet'
import { newForm } from './editor'
import { EventEditor } from './EventEditor'
import { useHouseholdZone } from './hooks'

type Props = { householdId: string; day: string; onClose: () => void; onDone: (said: string) => void }

/** "Nuevo evento" on a household day (page and widget). */
export function NewEventSheet({ householdId, day, onClose, onDone }: Props) {
  const timeZone = useHouseholdZone(householdId)
  const [initial] = useState(() => newForm(day, timeZone))
  return (
    <Sheet open onClose={onClose} title="Nuevo evento">
      <EventEditor householdId={householdId} target={{ kind: 'create' }} initial={initial} onCancel={onClose} onDone={onDone} />
    </Sheet>
  )
}
