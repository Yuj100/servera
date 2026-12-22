import { useNavigate } from '@tanstack/react-router'
import { serverRoute } from '@/app/router'
import { NotYours } from '@/components/NotYours'
import { Page } from '@/components/Page'
import { Button } from '@/components/ui/Button'
import { EmptyState, PageError } from '@/components/ui/EmptyState'
import { errorMessage } from '@/lib/api'
import { useIsAdmin } from '@/lib/queries'
import { useFailure } from '@/lib/useFailure'
import { AddServerDialog } from './AddServerDialog'
import { ServerShape } from './NodesPage'
import { useAddServer, useServers, useTold } from './servers'
import { ServerView } from './ServerView'

/** One server, at its own address. */
export function NodePage() {
  const { serverId } = serverRoute.useParams()
  const navigate = useNavigate()
  const servers = useServers()
  const failure = useFailure({ data: servers.list, error: servers.error })
  const isAdmin = useIsAdmin()
  const adding = useAddServer()
  const told = useTold()
  if (!isAdmin) return <NotYours who="administrators" />
  if (failure) return <PageError className="h-full" message={errorMessage(failure)} onRetry={() => void servers.refetch()} />
  if (!servers.list || !told.ready) return <ServerShape />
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
