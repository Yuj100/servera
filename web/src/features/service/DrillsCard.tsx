import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { ErrorState } from '@/components/ui/EmptyState'
import { InfoTip } from '@/components/ui/InfoTip'
import { api, errorMessage } from '@/lib/api'
import { relativeTime } from '@/lib/format'
import { keys } from '@/lib/queries'
import type { ServiceContext } from './ServicePage'

/** Restore drills: the latest backup restored into a throwaway database and verified. */
export function DrillsCard({ ctx, intervalDays }: { ctx: ServiceContext; intervalDays?: number }) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const qc = useQueryClient()
  const key = keys.drills(service.id, envId)
  const drills = useQuery({
    queryKey: key,
    queryFn: () => api.drills(service.id, envId),
    refetchInterval: (q) => (q.state.data?.some((d) => d.status === 'running') ? 3000 : false),
  })
  const run = useMutation({
    mutationFn: () => api.runDrill(service.id, envId),
    onSuccess: () => {
      toast.success('Restore drill started')
      setTimeout(() => void qc.invalidateQueries({ queryKey: key }), 500)
    },
  })
  const last = drills.data?.[0]
  const every = intervalDays === -1 ? 'Off' : `Every ${intervalDays && intervalDays > 0 ? intervalDays : 7} days`
  const result =
    last?.status === 'succeeded' ? 'Passed' : last?.status === 'running' ? 'Running' : last ? 'Failed' : 'No drill yet'
  return (
    <section className="flex items-center gap-3" aria-labelledby="drills-title">
      <div className="min-w-0 flex-1">
        <h3 id="drills-title" className="flex items-center gap-1.5 text-lead font-semibold tracking-tight">
          Restore drills
          <InfoTip>
            The latest backup is restored into a throwaway database, from the off-site copy when there is one, and
            checked. A failure is sent to the project’s webhooks.
          </InfoTip>
        </h3>
        <p className="mt-0.5 text-body text-fg-muted">
          <span className={last && last.status !== 'succeeded' && last.status !== 'running' ? 'text-danger' : undefined}>
            {result}
          </span>
          {last && <> {relativeTime(last.startedAt)}</>} · {every}
        </p>
        {last?.status === 'failed' && last.detail && (
          <p className="mt-0.5 truncate text-xs text-fg-subtle" title={last.detail}>
            {last.detail}
          </p>
        )}
        {drills.isError && <ErrorState message={errorMessage(drills.error)} />}
      </div>
      <Button size="sm" onClick={() => run.mutate()} loading={run.isPending} disabled={last?.status === 'running'}>
        Run Drill
      </Button>
    </section>
  )
}
