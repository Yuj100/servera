import { useNavigate } from '@tanstack/react-router'
import { serverRoute } from '@/app/router'
import { NotYours } from '@/components/NotYours'
import { PageError } from '@/components/ui/EmptyState'
import { Gone } from '@/features/project/Gone'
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
  if (failure) return <PageError page error={failure} onRetry={() => servers.refetch()} />
  if (!servers.list || !told.ready) return <ServerShape />
  const node = servers.list.find((n) => n.id === serverId)
  return (
    <>
      {node ? (
        <ServerView key={node.id} node={node} servers={servers.list} told={told} onAdd={adding.add} />
      ) : (
        <Gone what="server" was="removed" action="All Servers" onAction={() => void navigate({ to: '/servers', replace: true })} />
      )}
      <AddServerDialog open={adding.open} onOpenChange={adding.onOpenChange} />
    </>
  )
}
