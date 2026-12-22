import { useNavigate } from '@tanstack/react-router'
import { Ban, CircleStop, Play, Square, SquareTerminal, Sunrise, Trash2 } from 'lucide-react'
import { DeployIcon, RedeployIcon } from '@/components/ui/acts'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useRef, useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { DeleteServiceDialog } from '@/components/DeleteServiceDialog'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { api } from '@/lib/api'
import { keys, useCancelDeployment, useDeploy, useRedeploy } from '@/lib/queries'
import { isInProgress, serves } from '@/lib/status'
import type { CanvasService } from '@/lib/types'
import { useCanDeploy, useIsProjectAdmin } from '@/lib/workspace'
import { runsWith } from './deployment'

export interface ServiceAction {
  id: 'deploy' | 'redeploy' | 'run' | 'wake' | 'cancel' | 'terminal' | 'stop' | 'delete'
  label: string
  icon: ReactNode
  run: () => void
  danger?: boolean
  pending?: boolean
  /** It stands beside the state as a button: `main` when nothing can happen before it, `side` when it only may be done. */
  button?: 'main' | 'side'
}

/**
 * What can be done to a service now, in one order and with one set of words, for its page's menu, a
 * right-click on its card, and Search. `dialogs` has to be rendered beside whatever shows them.
 * What became of it is seen where the service is in view; `elsewhere`, a message says it.
 */
export function useServiceActions(projectId: string, environmentId: string, node: CanvasService, { elsewhere = false } = {}): { actions: ServiceAction[]; dialogs: ReactNode } {
  const { service, config, deployment: d, state, failed } = node
  const cron = !!runsWith(node).deploy.cronSchedule
  const navigate = useNavigate()
  const qc = useQueryClient()
  const admin = useIsProjectAdmin(projectId)
  const canDeploy = useCanDeploy(projectId)
  const redeploy = useRedeploy(projectId, environmentId)
  const deploy = useDeploy(projectId, environmentId)
  const cancel = useCancelDeployment(projectId, environmentId)
  const [ask, setAsk] = useState<'stop' | 'delete' | null>(null)
  const stopped = useRef('') // the deployment already told to stop: a double click tells it once
  const wake = useMutation({
    mutationFn: () => api.wakeService(service.id, environmentId),
    onSuccess: () => {
      if (elsewhere) toast(`${service.name} is waking up`)
      void qc.invalidateQueries({ queryKey: keys.canvas(projectId, environmentId) })
    },
  })
  // What the list of runs last saw: nothing is asked for here.
  const runs = useQuery({ queryKey: keys.cronRuns(service.id, environmentId), queryFn: () => api.cronRuns(service.id, environmentId), enabled: false })
  const running = runs.data?.runs.some((r) => r.status === 'running')
  const runNow = useMutation({
    mutationFn: async () => void (running ? await api.stopCron(service.id, environmentId) : await api.runCron(service.id, environmentId)),
    // It says so itself: it opens in the list of runs as soon as it is recorded. Until the list has been
    // read anew the button waits: a second press would be the opposite of the first.
    onSuccess: async () => {
      const read = () => qc.invalidateQueries({ queryKey: keys.cronRuns(service.id, environmentId) })
      setTimeout(() => void read(), 1000)
      await new Promise((done) => setTimeout(done, 200))
      await read()
    },
  })

  const bucket = service.kind === 'bucket'
  const going = node.next ?? (d && isInProgress(d.status) ? d : undefined)
  const up = serves(state)
  const off = d?.status === 'removed'
  const actions: ServiceAction[] = []
  // What the server lets a viewer, or someone who is no project admin, do is all that is offered (routes.go).
  if (!bucket && canDeploy) {
    if (going) {
      actions.push({ id: 'cancel', label: 'Cancel Deployment', icon: <Ban />, pending: cancel.isPending, run: () => cancel.mutate({ id: going.id, serviceId: service.id }) })
    } else {
      if (state?.is === 'asleep') actions.push({ id: 'wake', label: 'Wake Up', icon: <Sunrise />, button: 'side', pending: wake.isPending, run: () => wake.mutate() })
      if (cron && up) {
        actions.push({ id: 'run', label: running ? 'Stop Run' : 'Run Now', icon: running ? <CircleStop /> : <Play />, button: 'side', pending: runNow.isPending, run: () => runNow.mutate() })
      }
      // What its first deployment failed of is mended before it, so another try is not the first thing to do.
      if (!d && failed) {
        actions.push({
          id: 'redeploy',
          label: 'Redeploy',
          icon: <RedeployIcon />,
          pending: redeploy.isPending,
          run: () => redeploy.mutate({ id: failed.id, serviceId: service.id }, { onSuccess: () => void (elsewhere && toast(`Redeploying ${service.name}`)) }),
        })
      } else if (!d && config.source.type) actions.push({ id: 'deploy', label: 'Deploy', icon: <DeployIcon />, button: 'main', pending: deploy.isPending, run: () => deploy.mutate(service.id) })
      if (d) {
        actions.push({
          id: 'redeploy',
          label: off ? 'Start' : 'Redeploy',
          icon: off ? <Play /> : <RedeployIcon />,
          button: off ? 'main' : undefined,
          pending: redeploy.isPending,
          run: () => redeploy.mutate({ id: d.id, serviceId: service.id }, { onSuccess: () => void (elsewhere && toast(`${off ? 'Starting' : 'Redeploying'} ${service.name}`)) }),
        })
      }
    }
    // It opens in a running container, not in an idle or scheduled one's; a shell in a database is a
    // superuser's, so the server opens it for project admins only.
    if (state?.is === 'online' && (service.kind !== 'database' || admin)) {
      actions.push({
        id: 'terminal',
        label: 'Terminal',
        icon: <SquareTerminal />,
        run: () => void navigate({ to: '/projects/$projectId', params: { projectId }, search: (prev) => ({ ...prev, service: service.id, terminal: true }) }),
      })
    }
    if (d?.status === 'active' || d?.status === 'crashed') actions.push({ id: 'stop', label: 'Stop…', icon: <Square />, run: () => setAsk('stop') })
  }
  if (admin) actions.push({ id: 'delete', label: bucket ? 'Delete Bucket…' : 'Delete Service…', icon: <Trash2 />, danger: true, run: () => setAsk('delete') })

  return {
    actions,
    dialogs: (
      <>
        <ConfirmDialog
          open={ask === 'stop'}
          onOpenChange={(o) => !o && setAsk(null)}
          title={`Stop ${service.name}?`}
          description={service.kind === 'database' ? 'Apps that use it lose their connection until it is started again. Its data stays.' : cron ? 'It does not run again until you start it.' : 'It goes offline until it is started again.'}
          confirmLabel="Stop"
          danger
          loading={cancel.isPending}
          onConfirm={() => {
            if (!d || stopped.current === d.id) return
            stopped.current = d.id
            cancel.mutate(
              { id: d.id, serviceId: service.id },
              {
                onSuccess: () => {
                  setAsk(null)
                  if (elsewhere) toast.success(`${service.name} stopped`)
                },
                onError: () => (stopped.current = ''),
              },
            )
          }}
        />
        <DeleteServiceDialog
          service={service}
          projectId={projectId}
          open={ask === 'delete'}
          onOpenChange={(o) => !o && setAsk(null)}
          onDeleted={() => void navigate({ to: '/projects/$projectId', params: { projectId }, search: (prev) => ({ env: prev.env }) })}
        />
      </>
    ),
  }
}
