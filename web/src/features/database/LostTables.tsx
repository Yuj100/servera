import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { CircleCheck, Database } from 'lucide-react'
import { useCallback, useState } from 'react'
import { toast } from 'sonner'
import { DeleteServiceDialog } from '@/components/DeleteServiceDialog'
import { Dot, Group, Row } from '@/components/Pane'
import { Unread } from '@/components/Unread'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { MenuItem } from '@/components/ui/Menu'
import { api, errorMessage } from '@/lib/api'
import { keys, useCanvas, useLosses } from '@/lib/queries'
import { sentence } from '@/lib/sentence'
import type { DataLoss } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import { useNow } from '@/lib/useNow'
import { useCanDeploy, useIsProjectAdmin } from '@/lib/workspace'
import { restoredName } from '../backups/moments'
import type { ServiceContext } from '../service/ServicePage'
import { lossRow, openLosses, planWords, tableName } from './losses'
import { useLossNews } from './useLossNews'

/**
 * On a Postgres database whose tables disappeared: one line that says so, with the way back
 * (ADR 0107). First they are opened in a copy, then brought back from it.
 */
export function LostTables({ ctx }: { ctx: ServiceContext }) {
  const { projectId, environment, node } = ctx
  const losses = useLosses(projectId, environment.id, true)
  const failure = useFailure(losses)
  const admin = useIsProjectAdmin(projectId)
  const services = useCanvas(projectId, environment.id).data?.services
  const [done, setDone] = useState<string>()
  const [asking, setAsking] = useState(false)
  const offer = useCallback((copy: string) => {
    setDone(copy)
    setAsking(true)
  }, [])
  useLossNews(ctx, losses.data, admin ? offer : undefined)
  const open = openLosses(losses.data ?? [], node.service.id)
  const copy = services?.find((s) => s.service.id === done)?.service
  return (
    <>
      {(failure || open.length > 0) && (
        <Group>
          {failure && <Unread title="Whether tables are missing" error={failure} onRetry={losses.refetch} />}
          {open.map((l) => (
            <Loss key={l.id} loss={l} ctx={ctx} />
          ))}
        </Group>
      )}
      <DeleteServiceDialog service={copy ?? null} projectId={projectId} open={asking && !!copy} onOpenChange={setAsking} />
    </>
  )
}

function useLossActions({ projectId, environment }: ServiceContext) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const admin = useIsProjectAdmin(projectId)
  const queryKey = keys.losses(projectId, environment.id)
  const put = (l: DataLoss) => qc.setQueryData<DataLoss[]>(queryKey, (all) => all?.map((x) => (x.id === l.id ? l : x)))
  // Asked anew when it is refused: what the row says may be from before.
  const onError = () => void qc.invalidateQueries({ queryKey })
  const reopen = useMutation({ mutationFn: (l: DataLoss) => api.reopenLoss(l.id, restoredName(l.service, l.happenedAt)), onSuccess: put, onError })
  const back = useMutation({ mutationFn: api.bringBack, onSuccess: put, onError })
  const meant = useMutation({
    mutationFn: api.dismissLoss,
    onSuccess: (l) => {
      put(l)
      toast('Not a loss', { description: l.title, action: admin && !l.copy ? { label: `Open ${l.title.startsWith('The ') ? 'It' : 'Them'} Again`, onClick: () => reopen.mutate(l) } : undefined })
    },
  })
  const show = (service: string) => void navigate({ to: '/projects/$projectId', params: { projectId }, search: { env: environment.id, service } })
  return { reopen, back, meant, show }
}

/** One loss, on the database's page and, without its dot, on the copy's. */
export function Loss({ loss: l, ctx, onCopy }: { loss: DataLoss; ctx: ServiceContext; onCopy?: boolean }) {
  const now = useNow(60_000)
  const admin = useIsProjectAdmin(ctx.projectId)
  const member = useCanDeploy(ctx.projectId)
  const { reopen, back, meant, show } = useLossActions(ctx)
  const [asking, setAsking] = useState(false)
  const copy = l.copy?.serviceId
  const r = lossRow(l, now, onCopy)

  const button = r.step && admin && (
    <Button size="sm" loading={r.busy || reopen.isPending || back.isPending} onClick={() => (r.step === 'back' ? setAsking(true) : reopen.mutate(l))}>
      {r.step === 'back' ? `Bring ${r.one ? 'It' : 'Them'} Back…` : `Open ${r.one ? 'It' : 'Them'} Again`}
    </Button>
  )
  return (
    <>
      <Row
        // Too much to say beside a button on a phone: it goes under the words, in line with them.
        className={onCopy ? 'max-sm:[&>span:nth-of-type(1)]:basis-3/4' : 'max-sm:[&>button]:ml-auto max-sm:[&>span:nth-of-type(2)]:basis-3/4 max-sm:[&>span:nth-of-type(3)]:ml-6'}
        lead={!onCopy && <Dot tone={r.busy ? 'warning' : 'danger'} />}
        title={r.title}
        note={
          onCopy && !r.busy && !r.tone ? undefined : (
            <>
              {r.note}
              {r.problem && <span className="block text-warning">{r.problem}</span>}
            </>
          )
        }
        tone={r.tone}
        menuLabel={`More for ${l.title}`}
        menu={
          !onCopy && !r.busy && member ? (
            <>
              {copy && l.copy?.state === 'ready' && (
                <MenuItem icon={<Database />} onSelect={() => show(copy)}>
                  Open the Copy
                </MenuItem>
              )}
              <MenuItem icon={<CircleCheck />} onSelect={() => meant.mutate(l.id)}>
                Not a Loss
              </MenuItem>
            </>
          ) : undefined
        }
      >
        {button}
      </Row>
      <BringBackDialog loss={l} one={r.one} projectId={ctx.projectId} open={asking} onClose={() => setAsking(false)} onConfirm={() => back.mutate(l.id, { onSettled: () => setAsking(false) })} loading={back.isPending} />
    </>
  )
}

const LEFT = 5

/** What bringing them back would do, read from both databases, before it is done. */
function BringBackDialog({ loss: l, one, projectId, open, onClose, onConfirm, loading }: { loss: DataLoss; one: boolean; projectId: string; open: boolean; onClose: () => void; onConfirm: () => void; loading: boolean }) {
  const plan = useQuery({ queryKey: keys.backPlan(projectId, l.id), queryFn: () => api.backPlan(l.id), enabled: open, staleTime: 0, gcTime: 0, retry: false })
  const p = plan.data
  const left = p?.tables.filter((t) => t.action === 'skip') ?? []
  const stuck = plan.isError || !!p?.problem
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={(o) => !o && onClose()}
      title={one ? `Bring It Back into ${l.service}?` : `Bring the Tables Back into ${l.service}?`}
      description={plan.isError ? sentence(errorMessage(plan.error)) : p ? planWords(p, l.service) : 'Looking at both databases…'}
      confirmLabel={stuck ? 'Look Again' : one ? 'Bring It Back' : 'Bring Them Back'}
      loading={loading || (open && plan.isFetching)}
      onConfirm={stuck ? () => void plan.refetch() : onConfirm}
    >
      {p && left.length > 0 && (
        <div className="pane divide-y divide-border overflow-hidden">
          {left.slice(0, LEFT).map((t) => (
            <Row key={`${t.database}.${t.schema}.${t.name}`} title={tableName(t, p)} note={t.why} value="Left alone" />
          ))}
          {left.length > LEFT && <Row title={`${left.length - LEFT} more`} value="Left alone" />}
        </div>
      )}
    </ConfirmDialog>
  )
}
