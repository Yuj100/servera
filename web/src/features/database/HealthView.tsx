import { useMutation, useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { toast } from 'sonner'
import type { ProjectSearch } from '@/app/router'
import { Page } from '@/components/Page'
import { Dot, Group, Groups, Row, type Tone } from '@/components/Pane'
import { StateLine } from '@/components/StateLine'
import { Code } from '@/components/code/Code'
import { Button } from '@/components/ui/Button'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { PageError } from '@/components/ui/EmptyState'
import { Skeleton, SkeletonRows } from '@/components/ui/Skeleton'
import { Tooltip } from '@/components/ui/Tooltip'
import { api } from '@/lib/api'
import { keys, useDatabaseAction } from '@/lib/queries'
import type { DatabaseEngine, DBFinding } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import type { ServiceContext } from '../service/ServicePage'
import { overLine, Reload, TopLine } from './DataFrame'
import { factsOf, listOf, toSee, type Health } from './health'
import { HealthList, UnusedIndexes } from './HealthLists'
import type { DataPlace } from './place'
import { refusal } from './problem'

const TONES: Record<DBFinding['level'], [Tone, string?]> = { critical: ['danger', 'Urgent'], warning: ['warning', 'Warning'], info: ['neutral'], good: ['success'] }

/**
 * Health: what the numbers mean first, in words, each with what mends it; then the numbers. A
 * database that is well says so in a word.
 */
export function HealthView({
  ctx,
  engine,
  canEdit,
  place,
  onQuery,
}: {
  ctx: ServiceContext
  engine: DatabaseEngine
  canEdit: boolean
  place: DataPlace
  /** Goes to Query with this in the editor, and asks it at once when told to. */
  onQuery: (text: string, run?: boolean) => void
}) {
  const { id } = ctx.node.service
  const envId = ctx.environment.id
  const health = useQuery({ queryKey: keys.dbHealth(id, envId), queryFn: () => api.dbHealth(id, envId), refetchInterval: 30_000 })
  const again = useMutation({ mutationFn: () => health.refetch() })
  const failure = useFailure(health)
  const h = health.data
  const list = h && listOf(h, place.open)
  const close = () => place.go({ view: 'health' })
  return (
    <>
      <TopLine>
        <span className="flex-1" />
        <Reload busy={again.isPending} onReload={() => again.mutate()} />
      </TopLine>
      {h ? (
        <Page>
          <Groups>
            <Findings ctx={ctx} findings={toSee(h.findings)} canEdit={canEdit && engine !== 'redis'} place={place} onQuery={onQuery} />
            <Numbers h={h} place={place} />
          </Groups>
        </Page>
      ) : failure ? (
        <PageError page className={overLine} error={failure} message={refusal(failure)} onRetry={() => health.refetch()} />
      ) : (
        <Page>
          <Groups>
            <div className="animate-appear">
              <Skeleton className="h-8 w-36" />
            </div>
            <SkeletonRows rows={5} />
          </Groups>
        </Page>
      )}
      {list && <HealthList key={place.open} of={{ serviceId: id, envId }} list={list} name={place.open!} canVacuum={canEdit && engine === 'postgres'} place={place} onQuery={onQuery} onClose={close} />}
      {h && 'unusedIndexes' in h && place.open === 'indexes' && <UnusedIndexes of={{ serviceId: id, envId }} indexes={h.unusedIndexes} canDrop={canEdit} place={place} onClose={close} />}
    </>
  )
}

function Findings({ ctx, findings, canEdit, place, onQuery }: { ctx: ServiceContext; findings: DBFinding[]; canEdit: boolean; place: DataPlace; onQuery: (text: string, run?: boolean) => void }) {
  const { service, config, settingsChanged } = ctx.node
  const navigate = useNavigate()
  const action = useDatabaseAction(service.id, ctx.environment.id, (r) => {
    if (r.pendingDeploy) ctx.markPending()
    else toast.success(r.message)
  })
  // The library is loaded when the database starts, so what was turned on may wait for a deploy.
  const waits = (f: DBFinding) => f.action === 'enable-statements' && settingsChanged && !!config.database?.extensions?.includes('pg_stat_statements')
  const leads = (f: DBFinding): (() => void) | undefined => {
    if (f.place === 'indexes') return () => place.go({ view: 'health', open: 'indexes' }, true)
    if (f.place === 'slow-log') return () => onQuery('SLOWLOG GET 20', true)
    if (!f.place) return undefined
    return () => void navigate({ to: '.', search: (prev: ProjectSearch) => ({ ...prev, tab: 'settings' as const, section: f.place, target: SETTING[f.place!]?.target, open: undefined }) })
  }
  const well = findings.every((f) => f.level === 'info')
  return (
    <>
      {well && (
        <StateLine as="h2" mark={<DrawnCheck className="-ml-1 size-6 text-success" />} className="animate-appear">
          Healthy
        </StateLine>
      )}
      {findings.length > 0 && (
        <Group>
          {findings.map((f) => {
            const [tone, word] = TONES[f.level]
            const waiting = waits(f)
            return (
              <Row
                key={f.title}
                lead={<Dot tone={waiting ? 'change' : tone} label={word} />}
                title={<span className="whitespace-normal">{f.title}</span>}
                note={waiting ? 'Waiting for a deploy' : f.detail && <Detail f={f} />}
                tone={waiting ? 'change' : undefined}
                value={f.place && SETTING[f.place] ? <span className="text-caption">{SETTING[f.place]!.name}</span> : undefined}
                onPress={leads(f)}
              >
                {f.action && canEdit && !waiting && (
                  <Button size="sm" loading={action.isPending && action.variables.action === f.action} onClick={() => action.mutate({ action: f.action! })}>
                    {actionLabel(f.action)}
                  </Button>
                )}
              </Row>
            )
          })}
        </Group>
      )}
    </>
  )
}

/** Why it matters; of a query that runs, the query. */
function Detail({ f }: { f: DBFinding }) {
  if (!f.action?.startsWith('cancel:')) return f.detail
  return (
    <span className="line-clamp-5 font-mono" title={f.detail}>
      <Code lang="sql">{f.detail ?? ''}</Code>
    </span>
  )
}

/** The settings of the database a finding leads to. */
const SETTING: Partial<Record<string, { name: string; target: string }>> = {
  scale: { name: 'Memory', target: 'deploy.resources.memoryMB' },
  storage: { name: 'Volume', target: 'volume' },
  database: { name: 'Pooling', target: 'pooling' },
}

function actionLabel(action: string): string {
  if (action === 'vacuum') return 'Vacuum'
  if (action === 'enable-statements') return 'Turn On'
  return action.startsWith('cancel:') ? 'Cancel Query' : action
}

function Numbers({ h, place }: { h: Health; place: DataPlace }) {
  return (
    <Group>
      {factsOf(h).map((f) => (
        <Row
          key={f.name}
          title={
            f.hint ? (
              <Tooltip content={f.hint}>
                <span>{f.name}</span>
              </Tooltip>
            ) : (
              f.name
            )
          }
          value={f.value}
          onPress={f.opens && (() => place.go({ view: 'health', open: f.opens }, true))}
        />
      ))}
    </Group>
  )
}
