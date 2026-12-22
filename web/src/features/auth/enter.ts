import { useQueryClient, type QueryClient } from '@tanstack/react-query'
import { useRouter } from '@tanstack/react-router'
import { api, isApiError } from '@/lib/api'
import { keys, meQuery } from '@/lib/queries'
import { goThrough } from './door'

/** The longest the way in waits for what the page behind it shows. */
const PATIENCE = 800

/** Reads who has just signed in, for the page behind the door. */
export const readMe = (qc: QueryClient) =>
  qc.fetchQuery({ ...meQuery, staleTime: 0 }).catch((err: unknown) => {
    if (isApiError(err) && err.status === 401) throw new Error('Your browser did not keep you signed\u00a0in. Allow cookies for this address.')
    throw err
  })

/** Opens `href`, a path of the dashboard, for the one who has just signed in. */
export function useEnter() {
  const qc = useQueryClient()
  const router = useRouter()
  return async (href: string) => {
    // What was read for whoever was here before goes.
    qc.removeQueries({ type: 'inactive' })
    await readMe(qc)
    // What the page shows is read while the button still works, so that it stands there when the mark steps back.
    const read = Promise.all([
      router.preloadRoute({ to: href, href }),
      href === '/' && qc.prefetchQuery({ queryKey: keys.projects, queryFn: api.projects }),
    ])
    await Promise.race([read, new Promise((done) => setTimeout(done, PATIENCE))])
    await goThrough(() => router.navigate({ href, replace: true }))
  }
}
