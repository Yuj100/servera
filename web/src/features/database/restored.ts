import type { Canvas, EnvironmentChanges, Service, UUID } from '@/lib/types'

/**
 * Who uses the database another one was restored from, and who will use the restored one once it is
 * deployed: a variable that leads to it is among the changes that wait.
 */
export function usersOf({ services, connections }: Pick<Canvas, 'services' | 'connections'>, id: UUID, from: UUID, changes: EnvironmentChanges['services'] = []): { other: Service | undefined; using: Service[]; waiting: Service[] } {
  const all = services.map((s) => s.service)
  const apps = all.filter((s) => !s.standbyOf && !s.restoredFrom)
  return {
    other: all.find((s) => s.id === from),
    using: apps.filter((s) => connections.some((c) => c.from === s.id && c.to === from)),
    waiting: apps.filter((s) => {
      const waits = changes.find((x) => x.service.id === s.id)?.changes
      const keys = new Set([...(waits?.variables ?? []), ...(waits?.shared ?? [])].map((v) => v.key))
      return connections.some((c) => c.from === s.id && c.to === id && c.keys.some((k) => keys.has(k)))
    }),
  }
}
