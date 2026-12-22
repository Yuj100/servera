import { useNavigate, useSearch } from '@tanstack/react-router'
import { useCallback } from 'react'
import type { ProjectSearch } from '@/app/router'
import { useMediaQuery } from '@/lib/mediaQuery'
import type { DBTable } from '@/lib/types'

export type View = 'browse' | 'query' | 'health'

export interface DataPlace {
  view: View
  /** The table, collection or key the address names. */
  open: string | undefined
  /** The one that was open last in this window, for coming back without an address. */
  last: string | undefined
  go: (to: { view: View; open?: string }, push?: boolean) => void
}

const VIEWS: readonly string[] = ['browse', 'query', 'health']

/** Where one is in the Data place: in its address, so it can be linked to and Back goes back. */
export function useDataPlace(serviceId: string): DataPlace {
  const { section, open } = useSearch({ strict: false }) as ProjectSearch
  const navigate = useNavigate()
  const viewKey = `servera.db-view.${serviceId}`
  const openKey = `servera.db-open.${serviceId}`
  const known = section && VIEWS.includes(section) ? section : open ? 'browse' : sessionStorage.getItem(viewKey)
  const go = useCallback<DataPlace['go']>(
    ({ view, open }, push = false) => {
      sessionStorage.setItem(viewKey, view)
      if (open) sessionStorage.setItem(openKey, open)
      void navigate({
        to: '.',
        search: (prev: Record<string, unknown>) => ({ ...prev, section: view === 'browse' ? undefined : view, open }),
        replace: !push,
      })
    },
    [navigate, openKey, viewKey],
  )
  return { view: (known && VIEWS.includes(known) ? known : 'browse') as View, open, last: sessionStorage.getItem(openKey) ?? undefined, go }
}

/** A phone shows the list, then what is open from it, one at a time. */
export const useNarrow = () => useMediaQuery('(max-width: 47.99rem)')

/** A table as the address and the server name it: "public.orders". */
export const tableId = (t: DBTable) => `${t.schema}.${t.name}`
