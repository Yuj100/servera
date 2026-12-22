import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Ellipsis, LogOut, UserMinus } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { Choice } from '@/components/ui/Choice'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CopyField } from '@/components/ui/CopyField'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { Field, Input, Select } from '@/components/ui/Input'
import { MenuContent, MenuItem, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { absoluteTime, relativeTime } from '@/lib/format'
import { keys, meQuery } from '@/lib/queries'
import type { Member, Role, Workspace } from '@/lib/types'
import { setCurrentWorkspace, useWorkspace } from '@/lib/workspace'
import { Dot, Initials, Section, listClass } from '@/components/OldPane'

const ROLES: Array<{ role: Role; label: string; hint: string }> = [
  {
    role: 'viewer',
    label: 'Viewer',
    hint: 'Sees projects, logs and metrics, not variables; changes nothing.',
  },
  {
    role: 'member',
    label: 'Member',
    hint: 'Deploys, and changes services, variables and domains.',
  },
  {
    role: 'admin',
    label: 'Admin',
    hint: 'Also invites people and changes project settings.',
  },
  {
    role: 'owner',
    label: 'Owner',
    hint: 'Everything, including deleting projects and the workspace.',
  },
]
const roleLabel = (r: Role) => ROLES.find((x) => x.role === r)?.label ?? r

/**
 * Settings → Workspace → Members (ADR 0043): who is in the workspace and with what role, and the
 * invitations waiting. Owners and admins invite and change roles; everyone can leave.
 */
export function MembersSection({ workspace }: { workspace: Workspace }) {
  const navigate = useNavigate()
  const me = useQuery(meQuery)
  const myId = me.data?.user.id
  const canManage = workspace.role === 'owner' || workspace.role === 'admin'
  const isOwner = workspace.role === 'owner'
  const qc = useQueryClient()
  const key = keys.workspaceMembers(workspace.id)
  const data = useQuery({ queryKey: key, queryFn: () => api.members(workspace.id) })
  const reload = () => qc.invalidateQueries({ queryKey: key })
  const [inviting, setInviting] = useState(false)
  const [removing, setRemoving] = useState<Member | null>(null)
  const { workspaces } = useWorkspace()

  const setRole = useMutation({
    mutationFn: ({ userId, role }: { userId: string; role: Role }) => api.setMemberRole(workspace.id, userId, role),
    onSuccess: () => reload(),
  })
  const remove = useMutation({
    mutationFn: (userId: string) => api.removeMember(workspace.id, userId),
    onSuccess: async (_, userId) => {
      setRemoving(null)
      if (userId === myId) {
        const next = workspaces.find((w) => w.id !== workspace.id)
        if (next) setCurrentWorkspace(next.id)
        await qc.invalidateQueries({ queryKey: keys.me })
        await qc.invalidateQueries({ queryKey: keys.projects })
        void navigate({ to: '/' })
        toast.success(`You left ${workspace.name}`)
        return
      }
      await reload()
    },
  })
  const revoke = useMutation({
    mutationFn: (id: string) => api.revokeInvite(workspace.id, id),
    onSuccess: () => reload(),
  })

  if (data.isPending) return <SkeletonRows rows={3} />
  if (data.isError) return <ErrorState message={errorMessage(data.error)} onRetry={() => void data.refetch()} />
  const members = data.data.members
  const invites = data.data.invites ?? []
  // The last owner stays: no Leave for them, as the server would refuse it.
  const owners = members.filter((m) => m.role === 'owner').length
  const self = removing?.userId === myId

  return (
    <div className="flex flex-col gap-10">
      <Section
        title="Members"
        count={members.length}
        info={
          <span className="flex flex-col gap-1">
            {ROLES.map((r) => (
              <span key={r.role}>
                <span className="font-medium">{r.label}:</span> {r.hint}
              </span>
            ))}
          </span>
        }
        action={
          canManage && (
            <Button size="sm" variant="primary" onClick={() => setInviting(true)}>
              Invite People
            </Button>
          )
        }
      >
        <ul className={listClass}>
          {members.map((m) => (
            <MemberRow
              key={m.userId}
              member={m}
              self={m.userId === myId}
              // Owners manage everyone; admins everyone but owners, and never make one.
              canChange={canManage && m.userId !== myId && (isOwner || m.role !== 'owner')}
              isOwner={isOwner}
              busy={(setRole.isPending && setRole.variables?.userId === m.userId) || (remove.isPending && remove.variables === m.userId)}
              onRole={(role) => setRole.mutate({ userId: m.userId, role })}
              onRemove={() => setRemoving(m)}
              canLeave={!(m.role === 'owner' && owners === 1)}
            />
          ))}
        </ul>
      </Section>

      {canManage && invites.length > 0 && (
        <Section title="Invitations" count={invites.length} info="Waiting to be accepted. Each link works for 7 days, and only for its email address.">
          <ul className={listClass}>
            {invites.map((i) => (
              <li key={i.id} className={cn('flex items-center gap-3.5 rounded-control px-3 py-2.5', revoke.isPending && revoke.variables === i.id && 'opacity-60')}>
                <Initials name={i.email} className="bg-transparent shadow-[inset_0_0_0_1.5px_var(--border-strong)]" />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-body font-medium">{i.email}</span>
                  <span className="block truncate text-caption text-fg-muted">
                    Invited {relativeTime(i.createdAt)}
                    {i.invitedBy ? ` by ${i.invitedBy}` : ''}
                  </span>
                </span>
                <span className="w-28 shrink-0 text-caption text-fg-muted">{roleLabel(i.role)}</span>
                <span className="flex w-40 shrink-0 items-center justify-end gap-2 text-caption text-fg-muted" title={absoluteTime(i.expiresAt)}>
                  Expires {relativeTime(i.expiresAt)}
                  <Dot tone="change" />
                </span>
                <Button size="sm" variant="ghost" loading={revoke.isPending && revoke.variables === i.id} onClick={() => revoke.mutate(i.id)}>
                  Revoke
                </Button>
              </li>
            ))}
          </ul>
        </Section>
      )}

      <InviteDialog open={inviting} onOpenChange={setInviting} workspace={workspace} isOwner={isOwner} onInvited={reload} />
      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(o) => !o && setRemoving(null)}
        title={self ? `Leave ${workspace.name}?` : `Remove ${removing?.name || removing?.email} from ${workspace.name}?`}
        description={
          self
            ? 'Its projects disappear from your list. An owner or admin can invite you back.'
            : 'They lose access to its projects at once. Their account stays, and they can be invited again.'
        }
        confirmLabel={self ? 'Leave' : 'Remove'}
        danger
        loading={remove.isPending}
        onConfirm={() => removing && remove.mutate(removing.userId)}
      />
    </div>
  )
}

function MemberRow({
  member: m,
  self,
  canChange,
  isOwner,
  busy,
  onRole,
  onRemove,
  canLeave,
}: {
  member: Member
  self: boolean
  canChange: boolean
  isOwner: boolean
  busy: boolean
  onRole: (r: Role) => void
  onRemove: () => void
  canLeave: boolean
}) {
  const choices = ROLES.filter((r) => isOwner || r.role !== 'owner')
  const who = m.name || m.email
  return (
    <li className={cn('flex items-center gap-3.5 px-3 py-3 transition-colors hover:bg-surface-2/60', busy && 'opacity-60')}>
      <Initials name={who} src={m.avatar} />
      <span className="min-w-0 flex-1">
        <span className="flex items-center gap-2 text-body font-medium">
          <span className="truncate">{who}</span>
          {self && <span className="text-caption font-normal text-fg-subtle">you</span>}
        </span>
        <span className="block truncate text-caption text-fg-muted">
          {m.name ? `${m.email} · ` : ''}
          {m.disabled ? 'disabled by the identity provider' : `joined ${relativeTime(m.joinedAt)}`}
          {m.managed && ' · from a group'}
        </span>
      </span>
      <span className="w-32 shrink-0">
        {canChange ? (
          <Select aria-label={`Role of ${who}`} value={m.role} disabled={busy} onChange={(e) => onRole(e.target.value as Role)} className="h-8">
            {choices.map((r) => (
              <option key={r.role} value={r.role}>
                {r.label}
              </option>
            ))}
          </Select>
        ) : (
          <span className="pl-3 text-body text-fg-muted">{roleLabel(m.role)}</span>
        )}
      </span>
      <span className="flex w-8 shrink-0 justify-end">
        {(self ? canLeave : canChange) && (
          <MenuRoot>
            <MenuTrigger asChild>
              <IconButton size="sm" label={`More for ${who}`}>
                <Ellipsis className="size-4" />
              </IconButton>
            </MenuTrigger>
            <MenuContent align="end">
              {self ? (
                <MenuItem danger icon={<LogOut />} onSelect={onRemove}>
                  Leave Workspace…
                </MenuItem>
              ) : (
                <MenuItem danger icon={<UserMinus />} onSelect={onRemove}>
                  Remove from Workspace…
                </MenuItem>
              )}
            </MenuContent>
          </MenuRoot>
        )}
      </span>
    </li>
  )
}

/** Inviting someone: their email address and a role, then the link (and whether it was emailed). */
function InviteDialog({
  open,
  onOpenChange,
  workspace,
  isOwner,
  onInvited,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  workspace: Workspace
  isOwner: boolean
  onInvited: () => void
}) {
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<Role>('member')
  const invite = useMutation({
    mutationFn: () => api.createInvite(workspace.id, email.trim(), role),
    // The dialog shows a failure itself.
    meta: { silent: true },
    onSuccess: () => onInvited(),
  })
  const close = () => {
    onOpenChange(false)
    setTimeout(() => {
      setEmail('')
      setRole('member')
      invite.reset()
    }, 200)
  }
  const sent = invite.data
  const link = sent ? `${window.location.origin}/invite/${sent.token}` : ''
  return (
    <DialogRoot open={open} onOpenChange={(o) => (o ? onOpenChange(true) : close())}>
      <DialogContent size="lg" title={sent ? (sent.emailed ? 'Invitation sent' : 'Send the invitation link') : `Invite people to ${workspace.name}`}>
        {sent ? (
          <div className="flex flex-col gap-4">
            <p className="text-body text-fg-muted">
              {sent.emailed ? (
                <>
                  Emailed to <span className="font-medium text-fg">{sent.invite.email}</span>. The link below is the same, if they need it again.
                </>
              ) : (
                <>
                  Send this link to <span className="font-medium text-fg">{sent.invite.email}</span> however you like. It works for 7 days, and
                  only for that address.
                </>
              )}
            </p>
            {sent.emailError && <p className="text-caption text-warning">The email could not be sent: {sent.emailError}</p>}
            <CopyField value={link} label="Copy invitation link" />
            <DialogFooter>
              <Button
                variant="ghost"
                onClick={() => {
                  setEmail('')
                  invite.reset()
                }}
              >
                Invite Someone Else
              </Button>
              <Button variant="primary" onClick={close}>
                Done
              </Button>
            </DialogFooter>
          </div>
        ) : (
          <form
            className="flex flex-col gap-5"
            onSubmit={(e) => {
              e.preventDefault()
              if (email.trim()) invite.mutate()
            }}
          >
            <Field label="Email address" htmlFor="invite-email">
              <Input id="invite-email" type="email" required autoFocus placeholder="name@example.com" value={email} onChange={(e) => setEmail(e.target.value)} />
            </Field>
            <div className="flex flex-col gap-2">
              <span className="text-body font-medium">Role</span>
              <div role="radiogroup" aria-label="Role" className="grid grid-cols-2 gap-2">
                {ROLES.filter((r) => isOwner || r.role !== 'owner').map((r) => (
                  <Choice key={r.role} on={role === r.role} onSelect={() => setRole(r.role)} title={r.label} text={r.hint} />
                ))}
              </div>
            </div>
            {invite.error && <ErrorState message={errorMessage(invite.error)} />}
            <DialogFooter>
              <Button variant="ghost" onClick={close}>
                Cancel
              </Button>
              <Button type="submit" variant="primary" loading={invite.isPending} disabled={!email.trim()}>
                Invite
              </Button>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </DialogRoot>
  )
}
