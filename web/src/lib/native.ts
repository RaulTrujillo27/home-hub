// Native capability layer (ARCHITECTURE §9): browser-only APIs (push, share,
// camera…) go through here so the Capacitor app (E9) can plug its own
// implementation without touching the screens. Today only push, and on the
// web nothing is registered: callers fall back to the browser APIs.

/** Push subscription as the server takes it (POST /api/hub/push/subscriptions). */
export type PushSubscriptionData = { endpoint: string; keys: { p256dh: string; auth: string } }

/**
 * - supported: this device can receive push.
 * - ios-install: iPhone/iPad in Safari without the installed app (no PushManager there).
 * - unsupported: anything else without push.
 */
export type PushSupport = 'supported' | 'ios-install' | 'unsupported'

export type PushPermission = 'default' | 'granted' | 'denied'

/** What the app needs from a push transport (web: PushManager; E9: FCM). */
export interface PushPlatform {
  support(): PushSupport
  permission(): PushPermission
  /** Asks the person; only right after a tap. */
  requestPermission(): Promise<PushPermission>
  /** This device's subscription, if any (never asks for anything). */
  current(): Promise<PushSubscriptionData | null>
  subscribe(publicKey: string): Promise<PushSubscriptionData>
  /** Drops this device's subscription; nothing to do without one. */
  unsubscribe(): Promise<void>
}

let nativePushPlatform: PushPlatform | null = null

/** E9: the Capacitor shell registers its push transport at startup (null restores the browser one). */
export function registerNativePush(platform: PushPlatform | null) {
  nativePushPlatform = platform
}

export function nativePush(): PushPlatform | null {
  return nativePushPlatform
}
