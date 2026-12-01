import { ClientResponseError } from 'pocketbase'
import { pb } from '../../lib/pb'
import { deleteSubscription, getPushConfig, saveSubscription } from './api'
import { PushDeviceError, pushPlatform, withTimeout, type PushPermission } from './platform'

/**
 * Push on this device:
 * - unsupported / ios-install: cannot receive push here (iPhone: install the app first).
 * - denied: blocked in the browser or system settings.
 * - off: can be enabled (permission not asked yet, or no subscription).
 * - on: subscribed on this device.
 */
export type DeviceState = 'unsupported' | 'ios-install' | 'denied' | 'off' | 'on'

/** Logout waits at most this for the server to forget the device, then goes on. */
export const LOGOUT_SERVER_MS = 3_000
const LOGOUT_BROWSER_MS = 2_000

export async function deviceState(): Promise<DeviceState> {
  const p = pushPlatform()
  const support = p.support()
  if (support !== 'supported') return support
  const permission = p.permission()
  if (permission === 'denied') return 'denied'
  if (permission !== 'granted') return 'off'
  return (await p.current()) ? 'on' : 'off'
}

/**
 * Asks for the permission. Call it straight from the tap (before any await):
 * browsers, and iOS above all, only show the prompt after a user gesture.
 */
export function requestPushPermission(): Promise<PushPermission> {
  return pushPlatform().requestPermission()
}

/**
 * "Activar en este dispositivo": with the permission granted, subscribes and
 * hands the subscription to the server. If the server rejects it, the
 * browser subscription is dropped again so both sides agree. A denied or
 * dismissed prompt is a state, not an error.
 */
export async function enablePush(permission: Promise<PushPermission>, publicKey: string): Promise<DeviceState> {
  const result = await permission
  if (result === 'denied') return 'denied'
  if (result !== 'granted') return 'off'
  const p = pushPlatform()
  const sub = await p.subscribe(publicKey)
  try {
    await saveSubscription(sub)
  } catch (err) {
    // Best effort rollback; the server error is what the person needs to see.
    await p.unsubscribe().catch(() => undefined)
    throw err
  }
  return 'on'
}

/** "Desactivar en este dispositivo": the server forgets it first, then the browser. */
export async function disablePush(): Promise<DeviceState> {
  const p = pushPlatform()
  const sub = await p.current()
  if (sub) await deleteSubscription(sub.endpoint)
  await p.unsubscribe()
  return 'off'
}

let resyncedFor: string | null = null

/**
 * On app open with a session: hands this device's subscription to the server
 * again (idempotent upsert by endpoint). Covers a subscription the browser
 * renewed and a device that changed hands; once per user and app load.
 * Failures (offline, server without push, browser errors) wait for the next
 * open; anything else is a bug and propagates.
 */
export async function resyncPush(userId: string): Promise<void> {
  if (resyncedFor === userId) return
  resyncedFor = userId
  const p = pushPlatform()
  if (p.support() !== 'supported' || p.permission() !== 'granted') return
  try {
    const sub = await p.current()
    if (!sub) return
    const config = await getPushConfig()
    if (!config.enabled) return
    await saveSubscription(sub)
  } catch (err) {
    if (err instanceof ClientResponseError || err instanceof PushDeviceError) {
      resyncedFor = null
      return
    }
    throw err
  }
}

/** Test hook: lets the next resyncPush run again. */
export function resetPushResync() {
  resyncedFor = null
}

/**
 * Part of logout, before the session is cleared: the server forgets this
 * device (needs the session; at most LOGOUT_SERVER_MS) and the browser drops
 * the subscription. Never throws: logout goes on whatever happens here. With
 * the session already gone (rejected token) only the browser part runs; the
 * next send gets 410 and the server deletes it.
 */
export async function forgetPushDevice(): Promise<void> {
  resyncedFor = null
  const p = pushPlatform()
  try {
    // A native platform (E9) may throw here; logout must still go on.
    if (p.support() !== 'supported') return
  } catch {
    return
  }
  let endpoint: string | undefined
  try {
    endpoint = (await withTimeout(p.current(), LOGOUT_BROWSER_MS))?.endpoint
  } catch {
    // Unreadable: still try to unsubscribe below.
  }
  if (endpoint && pb.authStore.isValid) {
    try {
      await withTimeout(deleteSubscription(endpoint), LOGOUT_SERVER_MS)
    } catch {
      // Offline, slow or rejected: the unsubscribe below makes the next send fail with 410.
    }
  }
  try {
    await withTimeout(p.unsubscribe(), LOGOUT_BROWSER_MS)
  } catch {
    // Nothing else to do on this device; logout must go on.
  }
}
