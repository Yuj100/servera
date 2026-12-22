import * as DM from '@radix-ui/react-dropdown-menu'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Check, ChevronsUpDown, Plus, Settings2, X } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { toast } from 'sonner'
import { GitHubAccountChecklist } from '@/components/GitHubAccounts'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { IconButton } from '@/components/ui/IconButton'
import { Field, Input } from '@/components/ui/Input'
import { api } from '@/lib/api'
import { githubAccounts } from '@/lib/githubAccounts'
import { cn } from '@/lib/cn'
import { gitConnectionsQuery, githubQuery, keys, meQuery, useIsAdmin, useProjects } from '@/lib/queries'
import type { MyInvitation, Workspace } from '@/lib/types'
import { setCurrentWorkspace, useWorkspace } from '@/lib/workspace'

/**
 * The workspace in the bar (ADR 0042). Someone alone in their only workspace sees its name; with a
 * second workspace, another person or an invitation it is a menu: switch, join, see who is in it.
 */
export function WorkspaceSwitcher() {
  const { current, workspaces } = useWorkspace()
  const me = useQuery(meQuery)
  const invitations = me.data?.invitations ?? []
  const projects = useProjects()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [open, setOpen] = useState(false)
  const [creating, setCreating] = useState(false)
  const count = (id: string) => (projects.data ?? []).filter((p) => p.workspaceId === id).length
  const isAdmin = useIsAdmin()

  const people = useQuery({
    queryKey: keys.workspaceMembers(current?.id ?? ''),
    queryFn: () => api.members(current!.id),
    enabled: !!current,
    staleTime: 60_000,
  })
  const shared = (people.data?.members.length ?? 1) > 1
  if (workspaces.length < 2 && invitations.length === 0 && !shared) {
    return (
      <span className="flex min-w-0 items-center gap-2.5 text-subtitle font-semibold">
        {current && <WorkspaceLogo workspace={current} size="sm" />}
        <span className="truncate">{current?.name ?? 'Servera'}</span>
      </span>
    )
  }
  // Rows keep their names in line when only some workspaces have a logo.
  const anyLogo = workspaces.some((w) => w.logo)
  return (
    <>
      <DM.Root open={open} onOpenChange={setOpen}>
        <DM.Trigger
          className={cn(
            '-ml-1.5 flex h-9 max-w-[300px] items-center gap-2.5 rounded-control pr-2 pl-1.5 text-subtitle font-semibold outline-none transition-colors',
            'hover:bg-surface-2 focus-visible:ring-2 focus-visible:ring-accent/30 data-[state=open]:bg-surface-2',
          )}
          aria-label={`Workspace: ${current?.name ?? 'none'}${invitations.length ? `, ${invitations.length} ${invitations.length === 1 ? 'invitation' : 'invitations'}` : ''}`}
        >
          {current && <WorkspaceLogo workspace={current} size="sm" />}
          <span className={cn('truncate', !current?.logo && 'pl-1')}>{current?.name ?? 'Servera'}</span>
          {invitations.length > 0 && <span aria-hidden className="size-1.5 shrink-0 rounded-full bg-accent" />}
          <ChevronsUpDown className="size-3.5 shrink-0 text-fg-subtle" aria-hidden />
        </DM.Trigger>
        <DM.Portal>
          <DM.Content
            align="start"
            sideOffset={8}
            collisionPadding={8}
            className="z-50 w-[320px] max-w-[calc(100vw-1rem)] rounded-panel bg-material p-2 shadow-float backdrop-blur-2xl backdrop-saturate-150 origin-(--radix-dropdown-menu-content-transform-origin) data-[state=closed]:animate-menu-out data-[state=open]:animate-menu-in"
          >
            {invitations.length > 0 && (
              <>
                <DM.Label className="px-3 pt-2 pb-2 text-caption font-medium text-fg-subtle">Invitations</DM.Label>
                <div className="flex flex-col gap-0.5">
                  {invitations.map((inv) => (
                    <InvitationRow key={inv.id} invitation={inv} onJoined={() => setOpen(false)} />
                  ))}
                </div>
                {workspaces.length > 0 && <DM.Separator className="mx-2 my-2 h-px bg-border" />}
              </>
            )}
            {workspaces.length > 0 && <DM.Label className="px-3 pt-2 pb-2 text-caption font-medium text-fg-subtle">Workspaces</DM.Label>}
            <div className="flex max-h-[min(50vh,360px)] flex-col gap-0.5 overflow-y-auto">
              {workspaces.map((w) => {
                const on = w.id === current?.id
                const n = count(w.id)
                return (
                  <DM.Item
                    key={w.id}
                    onSelect={() => setCurrentWorkspace(w.id)}
                    className="flex cursor-default items-center gap-3 rounded-card px-2.5 py-2 outline-none select-none data-[highlighted]:bg-surface-3"
                  >
                    {w.logo ? <WorkspaceLogo workspace={w} /> : anyLogo && <span aria-hidden className="size-9 shrink-0" />}
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-lead font-medium text-fg">{w.name}</span>
                      <span className="block text-caption text-fg-muted">
                        {projects.isSuccess ? `${n} ${n === 1 ? 'project' : 'projects'}` : '\u00a0'}
                      </span>
                    </span>
                    {on && <Check className="size-4 shrink-0 text-fg" aria-label="Current" />}
                  </DM.Item>
                )
              })}
            </div>
            <DM.Separator className="mx-2 my-2 h-px bg-border" />
            {/* Workspaces run on the installation's servers: its administrator makes them (ADR 0042). */}
            {isAdmin && (
              <DM.Item
                onSelect={() => setCreating(true)}
                className="flex cursor-default items-center gap-3 rounded-card px-2.5 py-2 text-lead font-medium outline-none select-none data-[highlighted]:bg-surface-3"
              >
                <span className="flex size-9 shrink-0 items-center justify-center text-fg-muted">
                  <Plus className="size-4" />
                </span>
                New Workspace
              </DM.Item>
            )}
            <DM.Item
              // Owners and admins land on its settings; everyone else on its members.
              onSelect={() => void navigate({ to: '/settings/$pane', params: { pane: 'people' } })}
              className="flex cursor-default items-center gap-3 rounded-card px-2.5 py-2 text-lead font-medium outline-none select-none data-[highlighted]:bg-surface-3"
            >
              <span className="flex size-9 shrink-0 items-center justify-center text-fg-muted">
                <Settings2 className="size-4" />
              </span>
              People and Settings
            </DM.Item>
          </DM.Content>
        </DM.Portal>
      </DM.Root>

      <DialogRoot open={creating} onOpenChange={setCreating}>
        {creating && (
          <DialogContent title="New Workspace" description="Keep projects apart: work, side projects, a client. Servers and settings stay shared.">
            <NewWorkspaceForm
              onCancel={() => setCreating(false)}
              onCreated={async (ws) => {
                await qc.invalidateQueries({ queryKey: keys.me })
                setCurrentWorkspace(ws.id)
                setCreating(false)
                toast.success(`${ws.name} created`)
              }}
            />
          </DialogContent>
        )}
      </DialogRoot>
    </>
  )
}

/** An open invitation in the menu: the workspace, the role it brings, Join and Decline. */
function InvitationRow({ invitation: inv, onJoined }: { invitation: MyInvitation; onJoined: () => void }) {
  const qc = useQueryClient()
  const join = useMutation({
    mutationFn: () => api.acceptMyInvite(inv.id),
    onSuccess: async (r) => {
      await qc.invalidateQueries({ queryKey: keys.me })
      void qc.invalidateQueries({ queryKey: keys.projects })
      setCurrentWorkspace(r.workspaceId)
      onJoined()
      toast.success(`You joined ${inv.workspace}`)
    },
  })
  const decline = useMutation({
    mutationFn: () => api.declineMyInvite(inv.id),
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: keys.me })
      toast.success(`Declined the invitation to ${inv.workspace}`)
    },
  })
  return (
    <div className="flex items-center gap-3 rounded-card px-2.5 py-2">
      <span className="min-w-0 flex-1">
        <span className="block truncate text-lead font-medium text-fg">{inv.workspace}</span>
        <span className="block truncate text-caption text-fg-muted">
          As {inv.role}
          {inv.invitedBy && `, from ${inv.invitedBy}`}
        </span>
      </span>
      <IconButton size="sm" label={`Decline the invitation to ${inv.workspace}`} disabled={decline.isPending || join.isPending} onClick={() => decline.mutate()}>
        <X className="size-3.5" />
      </IconButton>
      <Button size="sm" loading={join.isPending} disabled={decline.isPending} onClick={() => join.mutate()}>
        Join
      </Button>
    </div>
  )
}

/**
 * A new workspace's name, and which of the installation's GitHub accounts it may use: all of them
 * unless unticked, so someone who works alone does nothing; untick for a client's workspace.
 */
function NewWorkspaceForm({ onCancel, onCreated }: { onCancel: () => void; onCreated: (ws: Workspace) => Promise<void> }) {
  const github = useQuery({ ...githubQuery, staleTime: 30_000 })
  const connections = useQuery({ ...gitConnectionsQuery, staleTime: 30_000 })
  const accounts = githubAccounts(github.data, connections.data)
  const [name, setName] = useState('')
  const [off, setOff] = useState<string[]>([])
  const create = useMutation({
    mutationFn: () =>
      api.createWorkspace(
        name.trim(),
        accounts.map((a) => a.id).filter((a) => !off.includes(a)),
      ),
    onSuccess: (ws) => onCreated(ws),
  })
  const go = (e: FormEvent) => {
    e.preventDefault()
    if (name.trim()) create.mutate()
  }
  return (
    <form onSubmit={go} className="flex flex-col gap-5">
      <Field label="Name" htmlFor="workspace-name">
        <Input id="workspace-name" autoFocus value={name} maxLength={60} placeholder="Side projects" onChange={(e) => setName(e.target.value)} />
      </Field>
      {accounts.length > 0 && (
        <div className="flex flex-col gap-2.5">
          <div>
            <p className="text-body font-medium">Git accounts</p>
            <p className="mt-0.5 text-caption text-fg-muted">
              Members of this workspace can deploy the private repositories of the ticked accounts. Change it later in Settings → Sources.
            </p>
          </div>
          <GitHubAccountChecklist
            accounts={accounts}
            isOn={(id) => !off.includes(id)}
            onToggle={(id) => setOff(off.includes(id) ? off.filter((x) => x !== id) : [...off, id])}
          />
        </div>
      )}
      <DialogFooter>
        <Button variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" variant="primary" loading={create.isPending} disabled={!name.trim()}>
          Create
        </Button>
      </DialogFooter>
    </form>
  )
}

/** A workspace's logo; without one, nothing: the name says which workspace it is. */
export function WorkspaceLogo({ workspace, size = 'md' }: { workspace: Workspace; size?: 'sm' | 'md' }) {
  const box = size === 'sm' ? 'size-6 rounded-xs' : 'size-9 rounded-control'
  if (!workspace.logo) return null
  return <img src={workspace.logo} alt="" className={cn('shrink-0 object-cover shadow-[0_0_0_1px_var(--border)]', box)} />
}
