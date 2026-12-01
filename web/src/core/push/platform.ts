import { nativePush, type PushPermission, type PushPlatform, type PushSubscriptionData, type PushSupport } from '../../lib/native'
import { isIos, isStandalone } from '../pwa/install'

/** How long subscribing waits for the service worker to be active. */
const SW_READY_MS = 10_000

/** A browser push API failed (no service worker, push service down, keys…): shown inline, never a crash. */
export class PushDeviceError extends Error {
  constructor(message: string, options?: { cause?: unknown }) {
    super(message, options)
    this.name = 'PushDeviceError'
  }
}

export function withTimeout<T>(promise: Promise<T>, ms: number, what = 'push'): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    const timer = setTimeout(() => reject(new PushDeviceError(`${what}: timeout`)), ms)
    promise.then(
      (v) => {
        clearTimeout(timer)
        resolve(v)
      },
      (e: unknown) => {
        clearTimeout(timer)
        reject(e)
      },
    )
  })
}

/** VAPID public key (base64url) → bytes for applicationServerKey. */
export function base64UrlToBytes(value: string): Uint8Array<ArrayBuffer> {
  const b64 = value.replace(/-/g, '+').replace(/_/g, '/').padEnd(Math.ceil(value.length / 4) * 4, '=')
  const raw = atob(b64)
  const out = new Uint8Array(new ArrayBuffer(raw.length))
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i)
  return out
}

function sameKey(current: ArrayBuffer | null | undefined, wanted: Uint8Array): boolean {
  if (!current) return false
  const a = new Uint8Array(current)
  return a.length === wanted.length && a.every((b, i) => b === wanted[i])
}

function toData(sub: PushSubscription): PushSubscriptionData {
  const json = sub.toJSON()
  const p256dh = json.keys?.p256dh
  const auth = json.keys?.auth
  if (!json.endpoint || !p256dh || !auth) throw new PushDeviceError('push: incomplete subscription')
  return { endpoint: json.endpoint, keys: { p256dh, auth } }
}

async function registration(): Promise<ServiceWorkerRegistration | undefined> {
  return navigator.serviceWorker.getRegistration()
}

/** Wraps any failure of the browser push APIs as a PushDeviceError. */
async function browser<T>(what: string, run: () => Promise<T>): Promise<T> {
  try {
    return await run()
  } catch (err) {
    if (err instanceof PushDeviceError) throw err
    throw new PushDeviceError(`push: ${what} failed`, { cause: err })
  }
}

/** Web Push through the service worker's PushManager. */
export const webPush: PushPlatform = {
  support(): PushSupport {
    if (typeof window === 'undefined' || typeof navigator === 'undefined') return 'unsupported'
    if ('serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window) return 'supported'
    // iPhone/iPad Safari only offers push to the app added to the home screen (iOS ≥ 16.4).
    return isIos(navigator.userAgent, navigator.maxTouchPoints ?? 0) && !isStandalone(window) ? 'ios-install' : 'unsupported'
  },
  permission: () => Notification.permission,
  requestPermission: () => browser('permission', () => Notification.requestPermission()),
  current: () =>
    browser('read', async () => {
      const sub = await (await registration())?.pushManager.getSubscription()
      return sub ? toData(sub) : null
    }),
  subscribe: (publicKey) =>
    browser('subscribe', async () => {
      const reg = await withTimeout(navigator.serviceWorker.ready, SW_READY_MS, 'service worker')
      const key = base64UrlToBytes(publicKey)
      let sub = await reg.pushManager.getSubscription()
      // Made with other server keys (rotated): it would never receive anything.
      if (sub && !sameKey(sub.options.applicationServerKey, key)) {
        await sub.unsubscribe()
        sub = null
      }
      sub ??= await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key })
      return toData(sub)
    }),
  unsubscribe: () =>
    browser('unsubscribe', async () => {
      const sub = await (await registration())?.pushManager.getSubscription()
      await sub?.unsubscribe()
    }),
}

/** The push transport of this device: the native one (E9) when registered, otherwise the browser's. */
export function pushPlatform(): PushPlatform {
  return nativePush() ?? webPush
}

export type { PushPermission, PushSubscriptionData, PushSupport }
