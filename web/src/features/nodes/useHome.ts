import { useQuery } from '@tanstack/react-query'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'
import { moving } from './home'

/** Where Servera itself runs, watched through its own move: while it is away the same is asked again. */
export function useHome() {
  const q = useQuery({
    queryKey: keys.home,
    queryFn: api.home,
    refetchInterval: (q) => (moving(q.state.data) ? 2000 : q.state.data?.address ? 5000 : 60_000),
    retry: (count, _): boolean => watching || count < 2,
    retryDelay: 2000,
  })
  const watching: boolean = moving(q.data)
  return { home: q.data, away: watching && q.failureCount > 0 }
}

/** The DNS records that lead to a server: looked up one by one, so asked only where they are shown. */
export const useNodeNames = (id: string, enabled: boolean) => useQuery({ queryKey: keys.nodeNames(id), queryFn: () => api.nodeNames(id), enabled, refetchInterval: 30_000 })
