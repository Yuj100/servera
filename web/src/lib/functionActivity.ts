import { useQuery } from '@tanstack/react-query'
import { api } from './api'
import { keys } from './queries'

/** What a serverless function is doing, from its gateway (ADR 0067); refreshed every few seconds. */
export function useFunctionActivity(serviceId: string, environmentId: string, enabled: boolean) {
  return useQuery({
    queryKey: keys.functionActivity(serviceId, environmentId),
    queryFn: () => api.functionActivity(serviceId, environmentId),
    enabled,
    refetchInterval: 5_000,
  })
}
