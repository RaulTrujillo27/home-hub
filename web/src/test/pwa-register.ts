// Stand-in for virtual:pwa-register/react in Vitest (the plugin only provides it to Vite builds/dev):
// no service worker and never a pending update. update.test.tsx mocks it to drive the notice.
export function useRegisterSW() {
  return {
    needRefresh: [false, () => {}],
    offlineReady: [false, () => {}],
    updateServiceWorker: async () => {},
  }
}
