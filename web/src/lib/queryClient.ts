import { QueryClient } from '@tanstack/react-query'

// networkMode 'always': without network a request fails at once with the
// "Sin conexión" error and its Reintentar, instead of pausing (an endless
// skeleton or a button stuck in "Guardando…").
export const queryClient = new QueryClient({
  defaultOptions: {
    queries: { staleTime: 30_000, retry: 1, refetchOnWindowFocus: false, networkMode: 'always' },
    mutations: { networkMode: 'always' },
  },
})
