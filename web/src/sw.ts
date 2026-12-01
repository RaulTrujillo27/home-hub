/// <reference lib="webworker" />
// Service worker (vite-plugin-pwa injectManifest, D2 of E8): the app shell as
// before plus Web Push. Compiled with tsconfig.sw.json; logic in ./sw/handlers.
import { cleanupOutdatedCaches, createHandlerBoundToURL, precacheAndRoute, type PrecacheEntry } from 'workbox-precaching'
import { NavigationRoute, registerRoute } from 'workbox-routing'
import { isSkipWaiting, openFromNotification, setupShell, showPush } from './sw/handlers'
import { SERVER_PATHS } from './sw/server-paths'

declare const self: ServiceWorkerGlobalScope & { __WB_MANIFEST: Array<PrecacheEntry | string> }

setupShell(
  {
    precacheAndRoute,
    cleanupOutdatedCaches,
    createHandlerBoundToURL,
    navigationRoute: (handler, options) => new NavigationRoute(handler, options),
    registerRoute,
  },
  self.__WB_MANIFEST,
  SERVER_PATHS,
)

self.addEventListener('message', (event) => {
  if (isSkipWaiting(event.data)) void self.skipWaiting()
})

self.addEventListener('push', (event) => {
  event.waitUntil(showPush(event.data, self.location.origin, self.registration))
})

self.addEventListener('notificationclick', (event) => {
  event.notification.close()
  const data: unknown = event.notification.data
  const url = typeof data === 'object' && data !== null ? (data as { url?: unknown }).url : undefined
  event.waitUntil(openFromNotification(url, self.location.origin, self.clients))
})
