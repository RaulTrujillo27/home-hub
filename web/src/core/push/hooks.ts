import { useEffect, useState } from 'react'
import { queryOptions } from '@tanstack/react-query'
import { getPreferences, getPushConfig, pushKeys } from './api'
import { deviceState, resyncPush } from './device'

export const pushConfigQuery = (userId: string) => queryOptions({ queryKey: pushKeys.config(userId), queryFn: getPushConfig })

/** Local state of this device: re-read on focus (the person may come back from unblocking it in Settings). */
export const pushDeviceQuery = (userId: string) =>
  queryOptions({ queryKey: pushKeys.device(userId), queryFn: deviceState, staleTime: 0, refetchOnWindowFocus: true, retry: false })

export const pushPreferencesQuery = (userId: string) => queryOptions({ queryKey: pushKeys.preferences(userId), queryFn: getPreferences })

/**
 * With a session, hands this device's push subscription to the server again
 * (once per user and app load). An unexpected error reaches the ErrorBoundary.
 */
export function usePushResync(userId: string | undefined) {
  const [error, setError] = useState<unknown>(null)
  useEffect(() => {
    if (userId) resyncPush(userId).catch(setError)
  }, [userId])
  if (error) throw error
}
