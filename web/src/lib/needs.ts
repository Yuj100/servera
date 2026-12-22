// The one state and the one list of what needs a person (ADR 0101): what the bar says, and the order
// its rows stand in.
import type { Need, NeedsList } from './types'
import { needsWord, rankWords, type Word } from './words'

/** What the state control says. A list that could not be read says so, whatever it said before. */
export function stateWord(list: NeedsList | undefined, failed: boolean): Word {
  if (failed || !list) return needsWord('unknown', 0, false)
  return needsWord(list.state, list.count, list.rows.some((r) => r.rank === 'broken'))
}

export interface NeedGroup {
  rank: Need['rank']
  label: string
  rows: Need[]
}

/** The rows under their headings, worst first; in a project its own come first. */
export function needGroups(rows: Need[], projectId?: string): NeedGroup[] {
  return (['broken', 'waiting', 'idea'] as const).flatMap((rank) => {
    const all = rows.filter((r) => r.rank === rank)
    if (all.length === 0) return []
    const own = all.filter((r) => projectId && r.projectId === projectId)
    return [{ rank, label: rankWords[rank].label, rows: [...own, ...all.filter((r) => !own.includes(r))] }]
  })
}

/** A row's place in this dashboard: the path of the address the server gives it. */
export function needPath(row: Need): string {
  try {
    const u = new URL(row.action.url, window.location.origin)
    return u.pathname + u.search
  } catch {
    return '/'
  }
}
