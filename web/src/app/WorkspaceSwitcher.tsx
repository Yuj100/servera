import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Building2, Mail, Plus } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { api } from '@/lib/api'
import { keys, meQuery, useIsAdmin } from '@/lib/queries'
import type { MyInvitation } from '@/lib/types'
import { setCurrentWorkspace, useWorkspace } from '@/lib/workspace'
import { NewWorkspaceDialog } from './NewWorkspaceDialog'
import { PathMenu } from './PathMenu'
import { pathName } from './barStyles'

/**
 * The workspace at the start of the path (ADR 0042). Someone alone in their only one sees the product's
 * name. It is a menu only where there is another one to go to, or an invitation.
 */
export function WorkspaceSwitcher() {
  const { current, workspaces } = useWorkspace()
  const invitations = useQuery(meQuery).data?.invitations ?? []
  const people = useQuery({
    queryKey: keys.workspaceMembers(current?.id ?? ''),
    queryFn: () => api.members(current!.id),
    enabled: !!current,
    staleTime: 60_000,
  })
  const isAdmin = useIsAdmin()
  const [creating, setCreating] = useState(false)
  const [asked, setAsked] = useState<MyInvitation | null>(null)

  const several = workspaces.length > 1 || invitations.length > 0
  // Until it is known who else is here, nothing: the name would be replaced by another.
  if (!several && people.isLoading) return null
  // Of one person alone the workspace has no name to say. When nobody could tell, it has.
  if (!several && (!current || people.data?.members.length === 1)) {
    return <span className="animate-fade-in px-1 text-lead font-semibold tracking-[-0.01em]">Servera</span>
  }
  const picture = current?.logo && <img src={current.logo} alt="" className="size-5 shrink-0 rounded-xs object-cover shadow-[0_0_0_1px_var(--border)]" />
  if (!several) {
    return (
      <span className={pathName}>
        {picture}
        <span className="truncate">{current!.name}</span>
      </span>
    )
  }
  const logos = workspaces.some((w) => w.logo)
  const icon = (logo?: string) => (logos ? logo ? <img src={logo} alt="" className="size-4 rounded object-cover" /> : <Building2 /> : undefined)
  return (
    <>
      <PathMenu
        label={`Workspace: ${current?.name ?? 'none'}${invitations.length ? `, ${invitations.length} ${invitations.length === 1 ? 'invitation' : 'invitations'}` : ''}. Switch workspace`}
        find="Search workspaces"
        current={current?.id}
        groups={[
          invitations.map((i) => ({ id: i.id, name: `Join ${i.workspace}…`, icon: logos && <Mail />, onSelect: () => setAsked(i) })),
          workspaces.map((w) => ({ id: w.id, name: w.name, icon: icon(w.logo), onSelect: () => setCurrentWorkspace(w.id) })),
        ]}
        // Workspaces run on the installation's servers: its administrator makes them.
        actions={isAdmin ? [{ id: 'new', name: 'New Workspace…', icon: <Plus />, onSelect: () => setCreating(true) }] : []}
      >
        {picture}
        <span className="truncate">{current?.name ?? 'Servera'}</span>
        {invitations.length > 0 && <span aria-hidden className="size-1.5 shrink-0 rounded-full bg-fg" />}
      </PathMenu>
      <NewWorkspaceDialog open={creating} onOpenChange={setCreating} />
      <Invitation invitation={asked} onClose={() => setAsked(null)} />
    </>
  )
}

const article = (role: MyInvitation['role']) => (role === 'owner' || role === 'admin' ? `an ${role}` : `a ${role}`)

/** An invitation is taken or declined; closing it leaves it for later. */
function Invitation({ invitation, onClose }: { invitation: MyInvitation | null; onClose: () => void }) {
  // What was asked stays readable while the dialog leaves.
  const [last, setLast] = useState(invitation)
  if (invitation && invitation !== last) setLast(invitation)
  const qc = useQueryClient()
  const answer = useMutation({
    mutationFn: async ({ id, join }: { id: string; join: boolean }) => (join ? (await api.acceptMyInvite(id)).workspaceId : void (await api.declineMyInvite(id))),
    onSuccess: async (joined) => {
      await qc.invalidateQueries({ queryKey: keys.me })
      void qc.invalidateQueries({ queryKey: keys.projects })
      if (joined) setCurrentWorkspace(joined)
      onClose()
    },
  })
  const going = answer.isPending ? answer.variables : undefined
  return (
    <DialogRoot open={invitation !== null} onOpenChange={(o) => !o && onClose()}>
      {last && (
        <DialogContent title={`Join ${last.workspace}?`} description={last.invitedBy ? `${last.invitedBy} invited you as ${article(last.role)}.` : `You are invited as ${article(last.role)}.`}>
          <DialogFooter>
            <Button loading={going?.join === false} disabled={!!going} onClick={() => answer.mutate({ id: last.id, join: false })}>
              Decline
            </Button>
            <Button variant="primary" loading={going?.join} disabled={!!going} onClick={() => answer.mutate({ id: last.id, join: true })}>
              Join
            </Button>
          </DialogFooter>
        </DialogContent>
      )}
    </DialogRoot>
  )
}
