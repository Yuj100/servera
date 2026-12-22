import type { ProjectListItem } from './types'

/** When something last happened in a project: its newest deployment, else its last edit. */
const lastActivity = (p: ProjectListItem) => Math.max(0, ...(p.preview ?? []).map((s) => (s.at ? Date.parse(s.at) : 0)), Date.parse(p.updatedAt) || 0)

/** Favorites first, then what was worked on last. */
export const byUse = (a: ProjectListItem, b: ProjectListItem) => Number(b.favorite) - Number(a.favorite) || lastActivity(b) - lastActivity(a)
