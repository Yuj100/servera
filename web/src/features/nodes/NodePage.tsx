import { useNavigate } from '@tanstack/react-router'
import { serverRoute } from '@/app/router'
import { Page } from '@/components/Page'
import { Button } from '@/components/ui/Button'
import { EmptyState, PageError } from '@/components/ui/EmptyState'
import { errorMessage } from '@/lib/api'
import { useIsAdmin } from '@/lib/queries'
import { AddServerDialog } from './AddServerDialog'
import { NotYours, ServerShape } from './NodesPage'
import { useAddServer, useServers, useTold } from './servers'
import { ServerView } from './ServerView'

/** One server, at its own address. */
export function NodePage() {
  const { serverId } = serverRoute.useParams()
  const navigate = useNavigate()
  const servers = useServers()
  const isAdmin = useIsAdmin()
  const adding = useAddServer()
  const told = useTold()
  if (!isAdmin) return <NotYours />
  if (servers.isPending || !told.ready) return <ServerShape />
  if (!servers.list) return <PageError className="h-full" message={errorMessage(servers.error)} onRetry={() => void servers.refetch()} />
  const node = servers.list.find((n) => n.id === serverId)
  return (
    <>
      {node ? (
        <ServerView key={node.id} node={node} servers={servers.list} told={told} onAdd={adding.add} />
      ) : (
        <Page>
          <EmptyState
            title="This server is not here"
            description="It may have been removed."
            action={
              <Button variant="primary" onClick={() => void navigate({ to: '/servers', replace: true })}>
                All Servers
              </Button>
            }
          />
        </Page>
      )}
      <AddServerDialog open={adding.open} onOpenChange={adding.onOpenChange} />
    </>
  )
}
