// What was opened last, for Search to begin with. Only ids are kept, in this browser: the names come from
// what the person can see now, so nothing shows that was deleted or belongs to someone else.
import { useRouterState } from '@tanstack/react-router'
import { useEffect } from 'react'

export interface Visit {
  kind: 'project' | 'service' | 'volume' | 'server' | 'extension' | 'pane'
  id: string
  /** What a service or a volume is in. */
  project?: string
  /** Named only when it is not the environment a project opens on. */
  env?: string
}

const KEY = 'servera.visits'
/** More than are shown: some of them will be gone, or be what is open. */
const MOST = 24

/** What an address opens, if it is something one goes back to. */
export function visitOf(path: string, search: { env?: string; service?: string; volume?: string } = {}): Visit | undefined {
  const [, place, id, under] = path.split('/')
  if (!id) return undefined
  if (place === 'servers') return { kind: 'server', id }
  if (place === 'settings' && id === 'extensions' && under && under !== 'install') return { kind: 'extension', id: under }
  if (place === 'settings') return { kind: 'pane', id }
  if (place !== 'projects') return undefined
  const env = search.env ? { env: search.env } : {}
  if (search.volume) return { kind: 'volume', id: search.volume, project: id, ...env }
  if (search.service) return { kind: 'service', id: search.service, project: id, ...env }
  return { kind: 'project', id, ...env }
}

export const sameVisit = (a: Visit, b: Visit) => a.kind === b.kind && a.id === b.id && a.env === b.env

/** The newest first, each once. */
export const withVisit = (list: Visit[], v: Visit): Visit[] => [v, ...list.filter((o) => !sameVisit(o, v))].slice(0, MOST)

export function readVisits(): Visit[] {
  try {
    const kept: unknown = JSON.parse(localStorage.getItem(KEY) ?? '[]')
    return Array.isArray(kept) ? kept.filter((v): v is Visit => typeof v?.id === 'string' && typeof v?.kind === 'string') : []
  } catch {
    return []
  }
}

/** For the window: remembers what is opened in it. */
export function useVisits() {
  const { pathname, search } = useRouterState({ select: (s) => s.location })
  const { env, service, volume } = search as { env?: string; service?: string; volume?: string }
  useEffect(() => {
    const visit = visitOf(pathname, { env, service, volume })
    if (!visit) return
    try {
      localStorage.setItem(KEY, JSON.stringify(withVisit(readVisits(), visit)))
    } catch {
      // private mode: Search begins with the projects instead
    }
  }, [pathname, env, service, volume])
}
