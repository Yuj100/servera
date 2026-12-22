import type { ProjectListItem } from './types'

/** When something last happened in a project: its newest deployment, else its last edit. */
const lastActivity = (p: ProjectListItem) => Math.max(0, ...(p.preview ?? []).map((s) => (s.at ? Date.parse(s.at) : 0)), Date.parse(p.updatedAt) || 0)

const byFavorite = (a: ProjectListItem, b: ProjectListItem) => Number(b.favorite) - Number(a.favorite)

/** Favorites first, then what was worked on last. */
export const byUse = (a: ProjectListItem, b: ProjectListItem) => byFavorite(a, b) || lastActivity(b) - lastActivity(a)

/**
 * The order of projects somebody is looking at: the one they stood in, so that a deployment moves none
 * from under a pointer. Those that were not there yet come `front` or last; a star still moves its
 * project at once.
 */
export function heldOrder(projects: ProjectListItem[], ids: string[], front: boolean): ProjectListItem[] {
  const at = new Map(ids.map((id, i) => [id, i]))
  const rest = front ? -1 : ids.length
  return [...projects].sort((a, b) => byFavorite(a, b) || (at.get(a.id) ?? rest) - (at.get(b.id) ?? rest) || byUse(a, b))
}
