import { useNavigate } from '@tanstack/react-router'
import { useCallback } from 'react'
import { projectRoute, type ProjectSearch } from '@/app/router'
import { Segmented } from '@/components/ui/Tabs'
import { type Go, LogStream } from '../logs/LogStream'
import { Requests } from '../logs/Requests'
import type { ServiceContext } from './ServicePage'

/** What `target` in an address asks for: all requests, or those of one class of answers. */
const asked = (target: string | undefined) => (target === 'http' ? '' : target && /^[1-5]xx$/.test(target) ? target : undefined)

/** What a service says, and, when it has a domain, what it is asked (experience.md, "A service"). */
export function LogsTab({ ctx }: { ctx: ServiceContext }) {
  const { service, domains, replicas } = ctx.node
  const search = projectRoute.useSearch()
  const navigate = useNavigate({ from: projectRoute.fullPath })
  const set = useCallback(
    (patch: Partial<ProjectSearch>, push = false) => void navigate({ search: (prev) => ({ ...prev, ...patch }), replace: !push }),
    [navigate],
  )
  const go: Go = set
  const requests = service.kind !== 'database' && domains.length > 0 ? asked(search.target) : undefined
  const lead = service.kind !== 'database' && domains.length > 0 && (
    <Segmented
      label="Show"
      value={requests === undefined ? 'output' : 'requests'}
      onChange={(v) => set({ target: v === 'requests' ? 'http' : undefined, q: undefined, from: undefined, until: undefined, log: undefined, request: undefined })}
      options={[
        { value: 'output', label: 'Output' },
        { value: 'requests', label: 'Requests' },
      ]}
    />
  )
  const shared = { projectId: ctx.projectId, envId: ctx.environment.id, service, lead }
  if (requests !== undefined) {
    return (
      <Requests
        {...shared}
        q={search.q ?? requests}
        onSearch={(q) => set({ target: 'http', q: q || undefined })}
        open={search.request}
        onOpen={(key) => set({ target: 'http', q: search.q ?? (requests || undefined), request: key ?? undefined }, key !== null && !search.request)}
        onLine={(log) => set({ target: undefined, q: undefined, request: undefined, log }, true)}
      />
    )
  }
  return <LogStream {...shared} replicas={(replicas?.length ?? 0) > 1} place={search} go={go} name={`${service.name}-logs`} />
}
