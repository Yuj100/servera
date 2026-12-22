import { useNavigate, useSearch } from '@tanstack/react-router'
import { useCallback, useEffect } from 'react'
import type { ProjectSearch } from '@/app/router'
import { useMediaQuery } from '@/lib/mediaQuery'
import type { DBTable } from '@/lib/types'

export type View = 'browse' | 'query' | 'health'

export interface DataPlace {
  view: View
  /** The table, collection or key the address names. */
  open: string | undefined
  /** The one that was open last, for coming back without an address. */
  last: string | undefined
  go: (to: { view: View; open?: string }, push?: boolean) => void
}

const VIEWS: readonly string[] = ['browse', 'query', 'health']

/**
 * Where one is in the Data place: in its address, so it can be linked to and Back goes back. A table
 * that was open is remembered for the next visit; a key, which may not live as long, for this window.
 */
export function useDataPlace(serviceId: string, of: 'tables' | 'keys'): DataPlace {
  const { section, open } = useSearch({ strict: false }) as ProjectSearch
  const navigate = useNavigate()
  const viewKey = `servera.db-view.${serviceId}`
  const openKey = `servera.db-open.${serviceId}`
  const known = section && VIEWS.includes(section) ? section : open ? 'browse' : sessionStorage.getItem(viewKey)
  const view = (known && VIEWS.includes(known) ? known : 'browse') as View
  const memory = of === 'tables' ? localStorage : sessionStorage
  // Seen in the address, by whichever way it was opened.
  useEffect(() => {
    if (view === 'browse' && open) memory.setItem(openKey, open)
  }, [memory, open, openKey, view])
  const go = useCallback<DataPlace['go']>(
    ({ view, open }, push = false) => {
      sessionStorage.setItem(viewKey, view)
      void navigate({
        to: '.',
        search: (prev: Record<string, unknown>) => ({ ...prev, section: view === 'browse' ? undefined : view, open }),
        replace: !push,
      })
    },
    [navigate, viewKey],
  )
  return { view, open, last: memory.getItem(openKey) ?? undefined, go }
}

/** A phone shows the list, then what is open from it, one at a time. */
export const useNarrow = () => useMediaQuery('(max-width: 47.99rem)')

/** A table as the address and the server name it: "public.orders". */
export const tableId = (t: DBTable) => `${t.schema}.${t.name}`

/** The table a first visit opens: not a tool's own, which begin with an underscore and come first. */
export const firstTable = (tables: DBTable[] | undefined) => tables?.find((t) => !t.name.startsWith('_')) ?? tables?.[0]
