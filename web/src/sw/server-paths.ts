/**
 * Paths answered by the Go server (API and the PocketBase dashboard). The
 * service worker never caches them nor answers them with the app shell, so no
 * household or user data can be served from a cache (see pwa-config.test.ts).
 */
export const SERVER_PATHS: readonly RegExp[] = [/^\/api(\/|$)/, /^\/_(\/|$)/]
