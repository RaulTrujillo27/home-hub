// Push handlers of the service worker as plain functions (testable in Vitest).
// Only types shared by the DOM and WebWorker libs: this file compiles in both
// the app (tests) and the service worker (src/sw.ts, tsconfig.sw.json).

/** Shown when the payload is missing or unreadable: a push is never silent (iOS revokes the subscription). */
export const FALLBACK_TITLE = 'Hub Familiar'
export const FALLBACK_BODY = 'Tienes un aviso nuevo'
const ICON = '/icon-192.png'
const MAX_TITLE = 120
const MAX_BODY = 300

/** What the push event carries (PushMessageData): read lazily, any of it may throw. */
export interface PushDataLike {
  json(): unknown
}

export interface NotificationTarget {
  showNotification(title: string, options?: NotificationOptions): Promise<void>
}

export interface WindowClientLike {
  readonly url: string
  focus(): Promise<unknown>
  navigate?(url: string): Promise<unknown>
}

export interface ClientsLike {
  matchAll(options: { type: 'window'; includeUncontrolled: boolean }): Promise<readonly WindowClientLike[]>
  openWindow(url: string): Promise<unknown>
}

export type ShownNotice = { title: string; options: NotificationOptions & { data: { url: string } } }

/**
 * Returns `raw` as a path of this app (`/…`), or null for anything else: other
 * origins, protocol-relative `//…`, backslashes, `javascript:`… Checked again
 * after normalizing, since dot segments can turn into `//host`.
 */
export function appPath(raw: unknown, origin: string): string | null {
  if (typeof raw !== 'string' || !raw.startsWith('/') || raw.startsWith('//') || raw.includes('\\')) return null
  try {
    const url = new URL(raw, origin)
    if (url.origin !== origin || url.pathname.startsWith('//')) return null
    return url.pathname + url.search + url.hash
  } catch {
    return null
  }
}

function text(value: unknown, max: number): string {
  return typeof value === 'string' ? value.trim().slice(0, max) : ''
}

/** Builds the notification from the server payload `{ title, body, url, tag }`, falling back on anything unreadable. */
export function noticeFromPush(data: PushDataLike | null | undefined, origin: string): ShownNotice {
  let p: Record<string, unknown> = {}
  try {
    const parsed = data?.json()
    if (parsed && typeof parsed === 'object') p = parsed as Record<string, unknown>
  } catch {
    // Not JSON (or no data): the fallback text below.
  }
  const title = text(p.title, MAX_TITLE)
  const body = text(p.body, MAX_BODY)
  const tag = text(p.tag, 64)
  return {
    title: title || FALLBACK_TITLE,
    options: {
      body: title ? body : body || FALLBACK_BODY,
      icon: ICON,
      ...(tag ? { tag } : {}),
      data: { url: appPath(p.url, origin) ?? '/' },
    },
  }
}

/** `push`: always shows a notification, also with an unreadable payload. */
export function showPush(data: PushDataLike | null | undefined, origin: string, target: NotificationTarget): Promise<void> {
  const { title, options } = noticeFromPush(data, origin)
  return target.showNotification(title, options)
}

/**
 * `notificationclick`: only paths of this app (anything else opens "/").
 * Focuses a window already on that page; otherwise takes an open window of
 * the app there; otherwise opens a new one. Without a session, the app's
 * login redirects as usual.
 */
export async function openFromNotification(url: unknown, origin: string, clients: ClientsLike): Promise<void> {
  const target = origin + (appPath(url, origin) ?? '/')
  const windows = (await clients.matchAll({ type: 'window', includeUncontrolled: true })).filter((c) => sameOrigin(c.url, origin))
  const exact = windows.find((c) => c.url === target)
  if (exact) {
    await exact.focus()
    return
  }
  for (const c of windows) {
    if (!c.navigate) continue
    try {
      // navigate() resolves to null when the window cannot be driven (not controlled).
      const moved = await c.navigate(target)
      if (moved) {
        await c.focus()
        return
      }
    } catch {
      // That window refused: try the next one or open a new window.
    }
  }
  await clients.openWindow(target)
}

function sameOrigin(url: string, origin: string): boolean {
  try {
    return new URL(url).origin === origin
  } catch {
    return false
  }
}

/** `message`: the "Actualizar" button (registerType 'prompt') asks the waiting worker to take over. */
export function isSkipWaiting(data: unknown): boolean {
  return typeof data === 'object' && data !== null && (data as { type?: unknown }).type === 'SKIP_WAITING'
}

/** The workbox pieces the shell needs, injected so the wiring can be tested. */
export interface ShellDeps<Entry, Handler, Route> {
  precacheAndRoute(entries: Entry[]): void
  cleanupOutdatedCaches(): void
  createHandlerBoundToURL(url: string): Handler
  navigationRoute(handler: Handler, options: { denylist: RegExp[] }): Route
  registerRoute(route: Route): unknown
}

/**
 * App shell only, as with generateSW before: precache the built files, answer
 * navigations with index.html except the server paths, and nothing else (no
 * runtime caching: /api always goes to the network).
 */
export function setupShell<Entry, Handler, Route>(deps: ShellDeps<Entry, Handler, Route>, manifest: Entry[], serverPaths: readonly RegExp[]) {
  deps.precacheAndRoute(manifest)
  deps.cleanupOutdatedCaches()
  deps.registerRoute(deps.navigationRoute(deps.createHandlerBoundToURL('index.html'), { denylist: [...serverPaths] }))
}
