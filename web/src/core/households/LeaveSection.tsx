import { useId, useState } from 'react'
import { Button } from '../../ui/Button'
import { Sheet } from '../../ui/Sheet'
import { expectedMessage } from '../auth/errors'
import { useLeaveHousehold } from './hooks'

/** "Salir de la casa" for any member, behind a confirmation dialog; the server's refusal (sole owner) shows inline. */
export function LeaveSection({ householdId, householdName }: { householdId: string; householdName: string }) {
  const titleId = useId()
  const [confirming, setConfirming] = useState(false)
  return (
    <section aria-labelledby={titleId} className="flex flex-col gap-3 rounded-2xl border border-slate-200 bg-white p-4">
      <h2 id={titleId} className="text-lg font-semibold">Salir</h2>
      <p className="text-sm text-slate-600">Dejarás de ver esta casa. Tu cuenta y tus otras casas no cambian.</p>
      <Button variant="secondary" onClick={() => setConfirming(true)} className="self-start text-red-700">
        Salir de la casa
      </Button>
      {confirming && <LeaveSheet householdId={householdId} householdName={householdName} onClose={() => setConfirming(false)} />}
    </section>
  )
}

function LeaveSheet({ householdId, householdName, onClose }: { householdId: string; householdName: string; onClose: () => void }) {
  const leave = useLeaveHousehold(householdId)
  const errorId = useId()
  const error = leave.error ? expectedMessage(leave.error, { hub: true }) : null
  return (
    <Sheet open onClose={onClose} title={`¿Salir de ${householdName}?`}>
      <p>Dejarás de tener acceso a la casa. Para volver, alguien que la gestione tendrá que añadirte otra vez.</p>
      {error && <p id={errorId} role="alert" className="text-sm font-medium text-red-700">{error}</p>}
      <div className="flex gap-2">
        <Button variant="danger" onClick={() => leave.mutate()} disabled={leave.isPending} aria-describedby={error ? errorId : undefined} className="flex-1">
          {leave.isPending ? 'Saliendo…' : 'Sí, salir'}
        </Button>
        <Button variant="secondary" autoFocus onClick={onClose} disabled={leave.isPending}>Cancelar</Button>
      </div>
    </Sheet>
  )
}
