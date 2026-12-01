import { pb } from '../../lib/pb'
import type { PushSubscriptionData } from '../../lib/native'

/** GET /api/hub/push/config: enabled = false when the server has no VAPID keys (D14). */
export type PushConfig = { enabled: boolean; publicKey: string }
/** A notice type of the modules enabled in some household of the person, with their choice (D1). */
export type PushPreference = { type: string; module: string; label: string; enabled: boolean }

const BASE = '/api/hub/push'

/** User-scoped keys (['me', userId, …]): wiped with the query cache on logout. */
export const pushKeys = {
  config: (userId: string) => ['me', userId, 'push', 'config'] as const,
  device: (userId: string) => ['me', userId, 'push', 'device'] as const,
  preferences: (userId: string) => ['me', userId, 'push', 'preferences'] as const,
}

// requestKey: null → never auto-cancelled by a parallel call to the same path.
export function getPushConfig(): Promise<PushConfig> {
  return pb.send<PushConfig>(`${BASE}/config`, { method: 'GET', requestKey: null })
}

export function saveSubscription(sub: PushSubscriptionData): Promise<void> {
  return pb.send<void>(`${BASE}/subscriptions`, { method: 'POST', body: sub, requestKey: null })
}

export function deleteSubscription(endpoint: string): Promise<void> {
  return pb.send<void>(`${BASE}/subscriptions`, { method: 'DELETE', body: { endpoint }, requestKey: null })
}

export async function getPreferences(): Promise<PushPreference[]> {
  return (await pb.send<{ types: PushPreference[] }>(`${BASE}/preferences`, { method: 'GET', requestKey: null })).types
}

export async function setPreference(type: string, enabled: boolean): Promise<PushPreference[]> {
  return (await pb.send<{ types: PushPreference[] }>(`${BASE}/preferences`, { method: 'PUT', body: { [type]: enabled }, requestKey: null })).types
}

export function sendTestPush(): Promise<{ sent: number }> {
  return pb.send<{ sent: number }>(`${BASE}/test`, { method: 'POST', requestKey: null })
}
