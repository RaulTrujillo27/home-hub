import { queryOptions } from '@tanstack/react-query'
import { ClientResponseError, type RecordModel } from 'pocketbase'
import { pb } from '../../lib/pb'
import { queryClient } from '../../lib/queryClient'
import { expectedMessage, isUnexpected } from '../auth/errors'

export type Household = RecordModel & { name: string; icon: string; timezone: string; currency: string }
export type HubUser = RecordModel & { name: string; birthday: string; allergies: string[] | null; dislikes: string[] | null }
export type Membership = RecordModel & {
  user: string
  household: string
  role: 'owner' | 'member'
  nickname: string
  relation: string
  color: string
  expand?: { household?: Household; user?: HubUser }
}
export type HouseholdData = Pick<Household, 'name' | 'icon' | 'timezone' | 'currency'>
export type MemberProfile = Pick<Membership, 'nickname' | 'relation' | 'color'>
export type GlobalProfile = { name: string; birthday: string; allergies: string[]; dislikes: string[] }

/**
 * Query keys: user-scoped data under ['me', userId], household-scoped data
 * under ['household', householdId] so switching household never mixes caches.
 */
export const keys = {
  myHouseholds: (userId: string) => ['me', userId, 'households'] as const,
  household: (householdId: string) => ['household', householdId] as const,
  members: (householdId: string) => ['household', householdId, 'members'] as const,
  modules: (householdId: string) => ['household', householdId, 'modules'] as const,
}

const LAST_KEY = 'hub.lastHousehold'

/** Last visited household id (no personal data); storage may be unavailable. */
export function getLastHousehold(): string | null {
  try {
    return localStorage.getItem(LAST_KEY)
  } catch {
    return null
  }
}

function setLastHousehold(id: string) {
  try {
    localStorage.setItem(LAST_KEY, id)
  } catch {
    // storage unavailable: the selector simply won't remember
  }
}

export function forgetLastHousehold(id: string) {
  try {
    if (localStorage.getItem(LAST_KEY) === id) localStorage.removeItem(LAST_KEY)
  } catch {
    // storage unavailable: nothing to forget
  }
}

/** 403/404: the household does not exist or the user is no longer a member. */
export function isGone(err: unknown): boolean {
  return err instanceof ClientResponseError && (err.status === 403 || err.status === 404)
}

const throwOnError = (err: unknown) => isUnexpected(err)

export const myHouseholdsQuery = (userId: string) =>
  queryOptions({
    queryKey: keys.myHouseholds(userId),
    queryFn: async () => {
      const list = await pb
        .collection('memberships')
        .getFullList<Membership>({ filter: pb.filter('user = {:userId}', { userId }), expand: 'household', requestKey: null })
      const households = list.flatMap((m) => (m.expand?.household ? [m.expand.household] : []))
      const last = getLastHousehold()
      if (last && !households.some((h) => h.id === last)) forgetLastHousehold(last)
      return households.sort((a, b) => a.name.localeCompare(b.name, 'es'))
    },
    throwOnError,
  })

export const householdQuery = (householdId: string) =>
  queryOptions({
    queryKey: keys.household(householdId),
    queryFn: async () => {
      try {
        const household = await pb.collection('households').getOne<Household>(householdId, { requestKey: null })
        setLastHousehold(household.id)
        return household
      } catch (err) {
        if (isGone(err)) {
          forgetLastHousehold(householdId)
          void queryClient.invalidateQueries({ queryKey: ['me'] })
        }
        throw err
      }
    },
    retry: (count, err) => !isGone(err) && count < 1,
    throwOnError,
  })

export const membersQuery = (householdId: string) =>
  queryOptions({
    queryKey: keys.members(householdId),
    queryFn: () =>
      pb.collection('memberships').getFullList<Membership>({
        filter: pb.filter('household = {:householdId}', { householdId }),
        expand: 'user',
        sort: 'joined_at',
        requestKey: null,
      }),
    throwOnError,
  })

const hubPath = (householdId: string) => `/api/hub/households/${encodeURIComponent(householdId)}`

export function updateHousehold(householdId: string, body: HouseholdData) {
  return pb.send<Household>(hubPath(householdId), { method: 'PATCH', body })
}

export function updateMemberProfile(householdId: string, body: MemberProfile) {
  return pb.send<Membership>(`${hubPath(householdId)}/profile`, { method: 'PATCH', body })
}

export type AddMemberResult = { membership: Membership; link: string; emailSent: boolean; message?: string }

/** Creates the account if needed and adds it to the household (owner or platform admin). */
export function addMember(householdId: string, body: { email: string; name: string }) {
  return pb.send<AddMemberResult>(`${hubPath(householdId)}/members`, { method: 'POST', body })
}

/** Removes the membership only; the account is never deleted. */
export function removeMember(householdId: string, userId: string) {
  return pb.send<void>(`${hubPath(householdId)}/members/${encodeURIComponent(userId)}`, { method: 'DELETE' })
}

/** Only profile fields: the server rejects account fields (email, role…). */
export function updateGlobalProfile(userId: string, p: GlobalProfile) {
  const birthday = p.birthday ? `${p.birthday} 00:00:00.000Z` : ''
  return pb.collection('users').update<HubUser>(userId, { ...p, birthday })
}

/**
 * Message for a users-collection error: our profile hook answers in Spanish
 * without field data; PocketBase's own field validation is English → generic.
 */
export function profileErrorMessage(err: unknown): string | null {
  const ours = err instanceof ClientResponseError && err.status === 400 && Object.keys(err.response?.data ?? {}).length === 0
  return expectedMessage(err, { hub: ours })
}

export const memberName = (m: Membership) => m.nickname || m.expand?.user?.name || 'Sin nombre'

/** "3 de mayo" from a UTC date string; birthdays carry no time zone. */
export function formatBirthday(value: string): string {
  const d = value ? new Date(value.replace(' ', 'T')) : null
  if (!d || Number.isNaN(d.getTime())) return ''
  return new Intl.DateTimeFormat('es-ES', { day: 'numeric', month: 'long', timeZone: 'UTC' }).format(d)
}
