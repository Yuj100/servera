import { MutationCache, QueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { errorMessage, isApiError } from '@/lib/api'
import { keys } from '@/lib/queries'

declare module '@tanstack/react-query' {
  interface Register {
    mutationMeta: {
      /** Set to true when the caller shows its own error UI. */
      silent?: boolean
    }
  }
}

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 2000,
      refetchOnWindowFocus: true,
      // Asked even when the browser is offline: the server may be this same computer. When nobody answers,
      // a page keeps what it shows and asks again once there is a network.
      networkMode: 'offlineFirst',
      retry: (count, err) => {
        if (isApiError(err) && err.status >= 400 && err.status < 500) return false
        return count < 2
      },
    },
    // What a person presses is done now or refused now, never later by itself.
    mutations: { networkMode: 'always' },
  },
  mutationCache: new MutationCache({
    onError: (err, _vars, _ctx, mutation) => {
      if (mutation.meta?.silent) return
      if (isApiError(err) && err.status === 401) return
      toast.error(errorMessage(err))
    },
  }),
})

/**
 * Forgets who was signed in, a moment later: whoever is asking just now reads the server's answer first,
 * which taking the question away would turn into a CancelledError.
 */
export function forgetMe() {
  setTimeout(() => queryClient.removeQueries({ queryKey: keys.me, fetchStatus: 'idle' }))
}
