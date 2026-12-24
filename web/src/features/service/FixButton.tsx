import { useNavigate } from '@tanstack/react-router'
import { Button } from '@/components/ui/Button'
import { LinkButton } from '@/components/ui/LinkButton'
import { sourceOf } from '@/lib/deploymentSource'
import type { Deployment } from '@/lib/types'
import type { Fix } from './deployment'
import type { useDeploymentActions } from './deploymentActions'
import type { ServiceContext } from './ServicePage'
import { useSetAndDeploy } from './useSetAndDeploy'

interface Props {
  ctx: ServiceContext
  d: Deployment
  fix: Fix | undefined
  actions: Pick<ReturnType<typeof useDeploymentActions>, 'canDeploy' | 'latest' | 'pending' | 'began'>
}

/** The way to what mends a failed deployment: a place, or the one press that does it. */
export function FixButton({ ctx, d, fix, actions }: Props) {
  const navigate = useNavigate()
  const set = useSetAndDeploy(ctx, { onStarted: actions.began })
  if (!fix) return null
  if ('checks' in fix) {
    const checks = checksUrl(d)
    return checks ? (
      <LinkButton primary href={checks}>
        {fix.label}
      </LinkButton>
    ) : null
  }
  if (!actions.canDeploy) return null
  const go = () => {
    if ('latest' in fix) actions.latest()
    else if ('port' in fix) set.use('networking.port', fix.port)
    else if ('ownServer' in fix) set.use('build.buildServer', false)
    else if ('servers' in fix) void navigate({ to: '/servers' })
    else if ('pane' in fix) void navigate({ to: '/settings/$pane', params: { pane: fix.pane } })
    else
      void navigate({
        to: '/projects/$projectId',
        params: { projectId: ctx.projectId },
        search: (prev) => ({ ...prev, service: ctx.node.service.id, deployment: undefined, tab: fix.tab, section: fix.section, target: fix.target }),
      })
  }
  return (
    <Button variant="primary" loading={('latest' in fix && actions.pending.latest) || set.isPending} onClick={go}>
      {fix.label}
    </Button>
  )
}

/** Where a commit's checks are, on servers whose address says which kind they are. */
function checksUrl(d: Deployment): string {
  const { commitUrl, provider } = sourceOf(d)
  if (!commitUrl) return ''
  return provider === 'github' ? `${commitUrl}/checks` : provider === 'gitlab' ? `${commitUrl}/pipelines` : commitUrl
}
