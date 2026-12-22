import { queryOptions, useQuery } from '@tanstack/react-query'
import { api, isApiError } from './api'
import { keys } from './queries'

/** The provider someone last signed in with, to send them back there when their day is over (ADR 0065). */
export const LAST_PROVIDER = 'servera.sso'
/** Set once a page has sent the browser there on its own: never twice in a row. */
export const TRIED_PROVIDER = 'servera.sso-tried'

/** Ends the session, and forgets the provider: the next sign-in is a choice, not a redirect. */
export async function signOut() {
  await api.logout().catch((err: unknown) => {
    // It had ended before.
    if (!isApiError(err) || err.status !== 401) throw err
  })
  localStorage.removeItem(LAST_PROVIDER)
}

/** How one signs in here: the identity providers, and whether a password will do. */
export const signInOptionsQuery = queryOptions({ queryKey: keys.signInOptions, queryFn: api.signInOptions, staleTime: 60_000 })

export function useSignInOptions() {
  return useQuery(signInOptionsQuery)
}

/** Signing in to a protected domain (ADR 0058) goes on through the server, not the dashboard. */
export const isEdge = (path?: string) => !!path?.startsWith('/api/edge/')

export function signInStartURL(id: string, redirect: string) {
  return `/api/v1/auth/sso/${id}/start?redirect=${encodeURIComponent(redirect)}`
}
