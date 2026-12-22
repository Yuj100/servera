import { useQuery } from '@tanstack/react-query'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'
import type { ServiceContext } from '../service/ServicePage'

/** The standby of a Postgres (ADR 0032) and what the servers think of taking over (ADR 0033). */
export function useStandby({ node, environment }: ServiceContext) {
  const { service } = node
  return useQuery({
    queryKey: keys.standby(service.id, environment.id),
    queryFn: () => api.standby(service.id, environment.id),
    refetchInterval: 5000,
    enabled: service.database?.engine === 'postgres' && !service.standbyOf,
  })
}
