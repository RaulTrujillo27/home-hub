import { queryOptions } from '@tanstack/react-query'
import { pb } from '../../lib/pb'
import { isUnexpected } from '../auth/errors'
import type { Household, HouseholdData, Membership } from '../households/api'

export type Role = 'owner' | 'member'
export type AdminMember = { userId: string; name: string; email: string; role: Role; nickname: string }
export type AdminHousehold = HouseholdData & { id: string; created: string; members: AdminMember[] }
export type AdminUser = { id: string; name: string; email: string; created: string; households: { id: string; name: string; role: Role }[] }
export type CodeStatus = 'active' | 'used' | 'revoked' | 'expired'
export type HouseholdCode = {
  id: string
  created: string
  created_by: string
  expires_at: string
  status: CodeStatus
  used_by: string
  used_at: string
  household: string
}
/** One-time secrets: kept only in the mutation state of the component that shows them. */
export type CreatedCode = { id: string; code: string; link: string; expiresAt: string }
export type AccessLink = { link: string; expiresAt: string }

/** Everything admin lives under ['admin'] (cleared on logout with the rest of the cache). */
export const adminKeys = {
  all: ['admin'] as const,
  households: ['admin', 'households'] as const,
  users: ['admin', 'users'] as const,
  codes: ['admin', 'household-codes'] as const,
}

const ADMIN = '/api/hub/admin'
// Our routes answer in Spanish: expected errors are shown inline as they come.
const throwOnError = (err: unknown) => isUnexpected(err, { hub: true })
// A 4xx answer (not admin, offline…) won't change by retrying at once: show it.
const retry = (count: number, err: unknown) => throwOnError(err) && count < 1
const list = <T>(path: string) => () => pb.send<T[]>(`${ADMIN}${path}`, { method: 'GET', requestKey: null })

export const adminHouseholdsQuery = () =>
  queryOptions({ queryKey: adminKeys.households, queryFn: list<AdminHousehold>('/households'), throwOnError, retry, staleTime: 0 })

export const adminUsersQuery = () =>
  queryOptions({ queryKey: adminKeys.users, queryFn: list<AdminUser>('/users'), throwOnError, retry, staleTime: 0 })

export const householdCodesQuery = () =>
  queryOptions({ queryKey: adminKeys.codes, queryFn: list<HouseholdCode>('/household-codes'), throwOnError, retry, staleTime: 0 })

export function createHousehold(body: HouseholdData) {
  return pb.send<Household>('/api/hub/households', { method: 'POST', body })
}

export function setMemberRole(householdId: string, userId: string, role: Role) {
  const path = `/api/hub/households/${encodeURIComponent(householdId)}/members/${encodeURIComponent(userId)}/role`
  return pb.send<Membership>(path, { method: 'PATCH', body: { role } })
}

export function createAccessLink(userId: string) {
  return pb.send<AccessLink>(`${ADMIN}/access-links/${encodeURIComponent(userId)}`, { method: 'POST' })
}

/** Omitting the days lets the server apply its default (14). */
export function createHouseholdCode(expiresInDays?: number) {
  return pb.send<CreatedCode>(`${ADMIN}/household-codes`, { method: 'POST', body: expiresInDays === undefined ? {} : { expiresInDays } })
}

export function revokeHouseholdCode(id: string) {
  return pb.send<void>(`${ADMIN}/household-codes/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

/** Days field: empty → server default; otherwise an integer in 1..90, or null when invalid. */
export function parseDays(raw: string): number | undefined | null {
  const value = raw.trim()
  if (!value) return undefined
  const n = Number(value)
  return Number.isInteger(n) && n >= 1 && n <= 90 ? n : null
}

/** PocketBase ("2026-05-03 10:00:00.000Z") or RFC 3339 date, shown in the device's time zone. */
export function formatDate(value: string, withTime = false): string {
  const d = value ? new Date(value.replace(' ', 'T')) : null
  if (!d || Number.isNaN(d.getTime())) return ''
  return new Intl.DateTimeFormat('es-ES', withTime ? { dateStyle: 'medium', timeStyle: 'short' } : { dateStyle: 'medium' }).format(d)
}

export const STATUS_LABEL: Record<CodeStatus, string> = { active: 'Activo', used: 'Usado', revoked: 'Revocado', expired: 'Caducado' }
