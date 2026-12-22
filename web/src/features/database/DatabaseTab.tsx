import { Activity, useState } from 'react'
import { NotYours } from '@/components/NotYours'
import { Button } from '@/components/ui/Button'
import { EmptyState } from '@/components/ui/EmptyState'
import { Segmented } from '@/components/ui/Tabs'
import { api } from '@/lib/api'
import { pendingChanges } from '@/lib/pending'
import { serviceWord } from '@/lib/status'
import type { DatabaseEngine } from '@/lib/types'
import { useCanDeploy, useIsProjectAdmin } from '@/lib/workspace'
import type { ServiceContext } from '../service/ServicePage'
import { useServiceActions } from '../service/serviceActions'
import { useCatalog } from './catalog'
import { DataFrame } from './DataFrame'
import { countEdits, toChanges } from './edits'
import { HealthView } from './HealthView'
import { useHeldEdits } from './held'
import { HeldChanges } from './HeldChanges'
import { MongoBrowse } from './MongoBrowse'
import { useDataPlace, type View } from './place'
import { QueryView } from './QueryView'
import { RedisBrowse } from './RedisBrowse'
import { toKeyWrite } from './redisEdits'
import { SqlBrowse } from './SqlBrowse'

const VIEWS: ReadonlyArray<{ value: View; label: string }> = [
  { value: 'browse', label: 'Browse' },
  { value: 'query', label: 'Query' },
  { value: 'health', label: 'Health' },
]

/**
 * A database's data (experience.md, "Database"): Browse to read and change it, Query to ask, Health
 * for what the numbers mean. Everything runs inside the database's own container (ADR 0026).
 */
export function DatabaseTab({ ctx }: { ctx: ServiceContext }) {
  const { service, deployment } = ctx.node
  const member = useCanDeploy(ctx.projectId)
  const engine = service.database?.engine
  // Who may only look around may not read what is in it (internal/server/routes.go).
  if (!member) return <NotYours who="viewers" />
  if (!engine) return <EmptyState className="h-full" title="This database cannot be browsed" description="servera connect opens it in its own client." />
  if (deployment?.status !== 'active') return <NotRunning ctx={ctx} />
  return <Data ctx={ctx} engine={engine} />
}

/** What a database that is off is, and the one thing that brings it back. */
function NotRunning({ ctx }: { ctx: ServiceContext }) {
  const { node, environment, projectId } = ctx
  const { actions, dialogs } = useServiceActions(projectId, environment.id, node)
  const start = actions.find((a) => a.id === 'wake' || a.id === 'deploy' || a.id === 'redeploy')
  return (
    <>
      <EmptyState
        className="h-full"
        title={`${node.service.name} is ${serviceWord(node.state).label.toLowerCase()}`}
        action={
          start && (
            <Button size="lg" variant="primary" loading={start.pending} onClick={start.run}>
              {start.label}
            </Button>
          )
        }
      />
      {dialogs}
    </>
  )
}

function Data({ ctx, engine }: { ctx: ServiceContext; engine: DatabaseEngine }) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const canEdit = useIsProjectAdmin(ctx.projectId)
  const place = useDataPlace(service.id, engine === 'redis' ? 'keys' : 'tables')
  const held = useHeldEdits(service.id, envId)
  const catalog = useCatalog(service.id, envId, engine)
  const { view, go } = place
  // A view is made when it is first opened, and keeps its place while another one is.
  const [opened, setOpened] = useState<View[]>([view])
  if (!opened.includes(view)) setOpened([...opened, view])
  const of = { projectId: ctx.projectId, serviceId: service.id, envId }
  const sql = engine === 'postgres' || engine === 'mysql' ? engine : undefined
  const [ask, setAsk] = useState<{ text: string; run?: boolean }>()
  const query = (text: string, run?: boolean) => {
    setAsk({ text, run })
    go({ view: 'query' }, true)
  }
  const last = sql && place.last ? `select * from ${place.last.replace(/^public\./, '')} limit 100` : undefined
  return (
    <DataFrame
      views={<Segmented label="View" value={view} onChange={(v) => go({ view: v, open: v === 'browse' ? place.last : undefined })} options={VIEWS} />}
      bar={
        engine !== 'mongo' && (
          <HeldChanges
            serviceId={service.id}
            envId={envId}
            held={held}
            what={sql ? 'table' : 'key'}
            write={async (id, t) => {
              if (sql) return (await api.dbApplyRows(service.id, envId, id, toChanges(t))).applied
              await api.dbWriteKey(service.id, envId, toKeyWrite(id, t))
              return countEdits(t)
            }}
            raised={pendingChanges(ctx.node).any}
          />
        )
      }
    >
      {opened.includes('browse') && (
        <Activity mode={view === 'browse' ? 'visible' : 'hidden'}>
          {sql ? (
            <SqlBrowse of={of} engine={sql} place={place} held={held} catalog={catalog} canEdit={canEdit} onQuery={query} />
          ) : engine === 'mongo' ? (
            <MongoBrowse of={of} place={place} canEdit={canEdit} onQuery={query} />
          ) : (
            <RedisBrowse of={of} place={place} held={held} canEdit={canEdit} />
          )}
        </Activity>
      )}
      {opened.includes('query') && (
        <Activity mode={view === 'query' ? 'visible' : 'hidden'}>
          <QueryView of={of} engine={engine} canEdit={canEdit} catalog={catalog} start={last} ask={ask} />
        </Activity>
      )}
      {opened.includes('health') && (
        <Activity mode={view === 'health' ? 'visible' : 'hidden'}>
          <HealthView ctx={ctx} engine={engine} canEdit={canEdit} place={place} onQuery={query} />
        </Activity>
      )}
    </DataFrame>
  )
}
