import { useEffect } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { forgetLastHousehold, keys } from '../households/api'

/**
 * The household is gone for this user (removed, deleted, someone else's or an
 * invalid id: the server answers the same): back to the selector with a
 * neutral notice, then drop every cached query of that household.
 */
export function LeaveHousehold({ householdId }: { householdId: string }) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  useEffect(() => {
    forgetLastHousehold(householdId)
    void navigate({ to: '/', search: { switch: true }, state: { notice: 'no-access' }, replace: true }).then(() => {
      qc.removeQueries({ queryKey: keys.household(householdId) })
      return qc.invalidateQueries({ queryKey: ['me'] })
    })
  }, [householdId, navigate, qc])
  return null
}
