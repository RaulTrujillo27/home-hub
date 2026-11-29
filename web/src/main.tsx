import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider } from '@tanstack/react-router'
import { queryClient } from './lib/queryClient'
import { router } from './core/router'
import { refreshSession } from './core/auth/session'
import { listenForInstallPrompt } from './core/pwa/install'
import './index.css'

// Renew the 30-day session on every app open; a rejected token logs out.
void refreshSession()
// Before rendering: Chrome may offer installing the app right away.
listenForInstallPrompt()

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </StrictMode>,
)
