import { useCallback } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useSession } from '../auth/session'
import { householdQuery, memberName, membersQuery } from './api'

/** The household record (already loaded by the household layout). */
export function useHousehold(householdId: string) {
  return useQuery(householdQuery(householdId)).data
}

/**
 * The current user's place in the household: their membership and whether
 * they manage it (owner, or platform admin even without membership). The
 * server enforces every permission; this only decides what the UI offers.
 */
export function useMembership(householdId: string) {
  const user = useSession()
  const members = useQuery(membersQuery(householdId))
  const mine = members.data?.find((m) => m.user === user?.id)
  const isAdmin = user?.platform_role === 'admin'
  return { members, mine, userId: user?.id ?? '', isAdmin, canManage: isAdmin || mine?.role === 'owner' }
}

export type Person = { name: string; color: string }

/**
 * Name and color to show for a user in this household: their nickname and
 * membership color, else the expanded account name, else "Alguien" (a former
 * member or an account this user cannot see).
 */
export function usePerson(householdId: string) {
  const { data } = useQuery(membersQuery(householdId))
  return useCallback(
    (userId: string, fallbackName?: string): Person => {
      const m = userId ? data?.find((x) => x.user === userId) : undefined
      if (m) return { name: memberName(m), color: m.color }
      return { name: fallbackName || 'Alguien', color: '' }
    },
    [data],
  )
}
