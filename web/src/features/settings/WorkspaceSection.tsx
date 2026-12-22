import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Check, ChevronRight } from 'lucide-react'
import { useRef, useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Input } from '@/components/ui/Input'
import { Spinner } from '@/components/ui/Spinner'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { squareLogo } from '@/lib/logo'
import { EmptyLogo } from '@/components/LogoPicker'
import { useFlash } from '@/lib/motion'
import { keys, useProjects } from '@/lib/queries'
import type { Workspace } from '@/lib/types'
import { setCurrentWorkspace, useWorkspace } from '@/lib/workspace'
import { Initials, SettingGroup, SettingRow } from '@/components/OldPane'

/**
 * Settings → Workspace → General (ADR 0042): the current workspace's logo and name, who is in it,
 * and deleting it. Owners and admins see it; the bar's menu leads here.
 */
export function WorkspaceSection({ workspace }: { workspace: Workspace }) {
  return (
    <div className="flex flex-col gap-10">
      <SettingGroup>
        <LogoRow workspace={workspace} />
        <NameRow key={workspace.id} workspace={workspace} />
      </SettingGroup>
      <SettingGroup title="Workspace management">
        <MembersRow workspace={workspace} />
        {workspace.role === 'owner' && <DeleteRow workspace={workspace} />}
      </SettingGroup>
    </div>
  )
}

const refreshMe = (qc: ReturnType<typeof useQueryClient>) => qc.invalidateQueries({ queryKey: keys.me })

/** The logo, as the bar shows it, with Upload (or Replace and Remove) on the right. */
function LogoRow({ workspace }: { workspace: Workspace }) {
  const qc = useQueryClient()
  const input = useRef<HTMLInputElement>(null)
  const upload = useMutation({
    mutationFn: async (file: File) => api.setWorkspaceLogo(workspace.id, await squareLogo(file)),
    onSuccess: () => refreshMe(qc),
  })
  const remove = useMutation({
    mutationFn: () => api.deleteWorkspaceLogo(workspace.id),
    onSuccess: () => refreshMe(qc),
  })
  return (
    <SettingRow
      lead={
        <button
          type="button"
          onClick={() => input.current?.click()}
          aria-label={workspace.logo ? 'Replace the logo' : 'Upload a logo'}
          className={cn(
            'group relative flex size-16 shrink-0 items-center justify-center overflow-hidden rounded-card',
            workspace.logo && 'shadow-[0_0_0_1px_var(--border)]',
          )}
        >
          {workspace.logo ? <img src={workspace.logo} alt="" className="size-full object-cover" /> : <EmptyLogo />}
          {upload.isPending && (
            <span className="absolute inset-0 flex items-center justify-center bg-surface/80">
              <Spinner className="size-4" />
            </span>
          )}
        </button>
      }
      title="Workspace logo"
      description="PNG, JPEG or WebP, cropped to a square. Shown next to the name in the bar."
    >
      {workspace.logo && (
        <Button variant="ghost" loading={remove.isPending} onClick={() => remove.mutate()}>
          Remove
        </Button>
      )}
      <Button variant="outline" loading={upload.isPending} onClick={() => input.current?.click()}>
        {workspace.logo ? 'Replace Logo' : 'Upload Logo'}
      </Button>
      <input
        ref={input}
        type="file"
        accept="image/png,image/jpeg,image/webp,image/gif,image/avif"
        className="hidden"
        onChange={(e) => {
          const f = e.target.files?.[0]
          e.target.value = ''
          if (f) upload.mutate(f)
        }}
      />
    </SettingRow>
  )
}

/** The name, saved when the field is left or Enter is pressed, with a check when it is. */
function NameRow({ workspace }: { workspace: Workspace }) {
  const qc = useQueryClient()
  const [name, setName] = useState(workspace.name)
  const [saved, flashSaved] = useFlash(1800)
  const save = useMutation({
    mutationFn: () => api.renameWorkspace(workspace.id, name.trim()),
    onSuccess: async () => {
      await refreshMe(qc)
      flashSaved()
    },
    onError: () => setName(workspace.name),
  })
  const commit = () => {
    if (!name.trim()) return setName(workspace.name)
    if (name.trim() !== workspace.name) save.mutate()
  }
  return (
    <SettingRow title="Workspace name" description="Shown in the workspace switcher and to everyone in it.">
      <form
        className="relative w-80"
        onSubmit={(e) => {
          e.preventDefault()
          commit()
        }}
      >
        <Input aria-label="Workspace name" maxLength={60} value={name} onChange={(e) => setName(e.target.value)} onBlur={commit} className="pr-9" />
        <span className="pointer-events-none absolute inset-y-0 right-3 flex items-center">
          {save.isPending ? <Spinner className="size-3.5" /> : saved && <Check className="size-4 text-success animate-pop" aria-label="Saved" />}
        </span>
      </form>
    </SettingRow>
  )
}

/** Who is in the workspace, at a glance; the row opens Members. */
function MembersRow({ workspace }: { workspace: Workspace }) {
  const data = useQuery({ queryKey: keys.workspaceMembers(workspace.id), queryFn: () => api.members(workspace.id) })
  const members = data.data?.members ?? []
  const invites = data.data?.invites?.length ?? 0
  const line = !data.data
    ? ' '
    : members.length <= 1
      ? `Only you have access${invites ? `; ${invites} ${invites === 1 ? 'invitation is' : 'invitations are'} waiting` : ''}.`
      : `${members.length} members${invites ? `, ${invites} ${invites === 1 ? 'invitation' : 'invitations'} waiting` : ''}.`
  return (
    <a href="#members" className="group -mx-3 block rounded-control px-3 transition-colors hover:bg-surface-2/60">
      <SettingRow title="Members" description={line}>
        <span className="flex -space-x-2">
          {members.slice(0, 4).map((m) => (
            <Initials key={m.userId} name={m.name || m.email} src={m.avatar} className="ring-2 ring-bg" />
          ))}
        </span>
        <ChevronRight className="size-4 text-fg-subtle transition-transform group-hover:translate-x-0.5" />
      </SettingRow>
    </a>
  )
}

/** Deleting the workspace: what stands in the way, if anything, and the name typed to confirm. */
function DeleteRow({ workspace }: { workspace: Workspace }) {
  const { workspaces } = useWorkspace()
  const projects = useProjects()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [confirm, setConfirm] = useState(false)
  const [why, setWhy] = useState(false)
  const n = (projects.data ?? []).filter((p) => p.workspaceId === workspace.id).length
  const last = workspaces.length <= 1
  const remove = useMutation({
    mutationFn: () => api.deleteWorkspace(workspace.id),
    onSuccess: async () => {
      const next = workspaces.find((w) => w.id !== workspace.id)
      if (next) setCurrentWorkspace(next.id)
      await refreshMe(qc)
      setConfirm(false)
      toast.success(`${workspace.name} deleted`)
      void navigate({ to: '/' })
    },
  })
  const blocked = last ? 'This is your only workspace.' : n > 0 ? `It has ${n} ${n === 1 ? 'project' : 'projects'}.` : undefined
  return (
    <>
      <SettingRow title="Delete workspace" description={blocked ?? 'It has no projects. Its members lose it from their lists.'}>
        {blocked ? (
          <button type="button" onClick={() => setWhy(true)} className="flex items-center gap-1 text-body font-medium text-fg transition-colors hover:text-fg-muted">
            View requirements
            <ChevronRight className="size-4" />
          </button>
        ) : (
          <Button variant="destructive" disabled={!projects.isSuccess} onClick={() => setConfirm(true)}>
            Delete Workspace…
          </Button>
        )}
      </SettingRow>
      <DialogRoot open={why} onOpenChange={setWhy}>
        <DialogContent title="Before deleting this workspace">
          <ul className="flex flex-col gap-3 text-body">
            <Requirement done={!last}>Another workspace to stay in: create one from the workspace menu in the bar.</Requirement>
            <Requirement done={n === 0}>
              No projects in it: move each to another workspace (the project's Settings → General) or delete it.
              {n > 0 && <span className="text-fg-muted"> It has {n} now.</span>}
            </Requirement>
          </ul>
          <DialogFooter>
            <Button variant="primary" onClick={() => setWhy(false)}>
              Done
            </Button>
          </DialogFooter>
        </DialogContent>
      </DialogRoot>
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        title={`Delete ${workspace.name}?`}
        description="Its members lose it from their lists. It cannot be undone."
        confirmLabel="Delete Workspace"
        confirmText={workspace.name}
        danger
        loading={remove.isPending}
        onConfirm={() => remove.mutate()}
      />
    </>
  )
}

function Requirement({ done, children }: { done: boolean; children: ReactNode }) {
  return (
    <li className="flex items-start gap-3">
      <span
        aria-label={done ? 'Done' : 'Not yet'}
        className={cn(
          'mt-0.5 flex size-5 shrink-0 items-center justify-center rounded-full',
          done ? 'bg-success text-bg' : 'shadow-[inset_0_0_0_1.5px_var(--border-strong)]',
        )}
      >
        {done && <Check className="size-3" strokeWidth={3} />}
      </span>
      <span>{children}</span>
    </li>
  )
}
