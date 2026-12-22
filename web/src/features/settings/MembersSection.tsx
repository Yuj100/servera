import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Check, ChevronDown, Copy, Link2, LogOut, Mail, Plus, UserMinus, X } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { ActionRow, EmptyRow, Group, Initials, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { MenuItem, MenuSeparator } from '@/components/ui/Menu'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { cn } from '@/lib/cn'
import { relativeTime } from '@/lib/format'
import { useFresh, withViewTransition } from '@/lib/motion'
import { keys, meQuery } from '@/lib/queries'
import type { Invite, Member, Role, Workspace } from '@/lib/types'
import { setCurrentWorkspace, useWorkspace } from '@/lib/workspace'
import { MenuFacts } from './MenuFacts'
import { InviteDialog, type Sent } from './people/InviteDialog'
import { inOrder, mayManage, roleLabel, rolesFor, sharedNames } from './people/people'
import { useKept } from './useKept'
import { Whole } from './Whole'

type People = Awaited<ReturnType<typeof api.members>>

const FIRST = 8

/** Settings → People (ADR 0043): everyone in the workspace with their role, and who was invited to it. */
export function MembersSection({ workspace }: { workspace: Workspace }) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const { workspaces } = useWorkspace()
  const myId = useQuery(meQuery).data?.user.id
  const key = keys.workspaceMembers(workspace.id)
  const people = useQuery({ queryKey: key, queryFn: () => api.members(workspace.id) })
  const reload = () => qc.invalidateQueries({ queryKey: key })
  const [all, setAll] = useState(false)
  const [inviting, setInviting] = useState<'form' | Sent>()
  const [removing, setRemoving] = useState<Member>()
  const asked = useKept(removing)
  const [fresh, markFresh] = useFresh(2400)

  const change = (next: (d: People) => People) => qc.setQueryData<People>(key, (d) => d && next(d))
  const setRole = useMutation({
    mutationFn: ({ userId, role }: { userId: string; role: Role }) => api.setMemberRole(workspace.id, userId, role),
    // The list is in order of role: the row travels to its new place.
    onSuccess: (_r, { userId, role }) => withViewTransition(() => change((d) => ({ ...d, members: d.members.map((m) => (m.userId === userId ? { ...m, role } : m)) }))),
    onSettled: reload,
  })
  const remove = useMutation({
    mutationFn: (userId: string) => api.removeMember(workspace.id, userId),
    onSuccess: async (_r, userId) => {
      setRemoving(undefined)
      if (userId !== myId) {
        withViewTransition(() => change((d) => ({ ...d, members: d.members.filter((m) => m.userId !== userId) })))
        return reload()
      }
      const next = workspaces.find((w) => w.id !== workspace.id)
      if (next) setCurrentWorkspace(next.id)
      await qc.invalidateQueries({ queryKey: keys.me })
      void qc.invalidateQueries({ queryKey: keys.projects })
      void navigate({ to: '/' })
      toast.success(`You left ${workspace.name}`)
    },
  })
  const revoke = useMutation({
    mutationFn: (id: string) => api.revokeInvite(workspace.id, id),
    onSuccess: (_r, id) => withViewTransition(() => change((d) => ({ ...d, invites: d.invites?.filter((i) => i.id !== id) }))),
    onSettled: reload,
  })
  // Inviting the same address again replaces its link.
  const inviteAgain = useMutation({ mutationFn: (i: Invite) => api.createInvite(workspace.id, i.email, i.role), onSuccess: setInviting, onSettled: reload })
  const invited = (sent: Sent) => {
    // Emailed: nothing is left to do. Otherwise the dialog goes on with the link.
    setInviting(sent.emailed ? undefined : sent)
    void reload()
    markFresh(sent.invite.id)
  }

  if (people.isPending) return <SkeletonRows rows={3} mark />
  if (people.isError) return <ErrorState message={errorMessage(people.error)} onRetry={() => void people.refetch()} />
  const manages = workspace.role === 'owner' || workspace.role === 'admin'
  const members = inOrder(people.data.members, myId)
  const invites = manages ? (people.data.invites ?? []) : []
  const same = sharedNames(members)
  const shown = all || members.length <= FIRST + 1 ? members : members.slice(0, FIRST)
  const onlyOwner = members.filter((m) => m.role === 'owner').length === 1
  const leaving = asked?.userId === myId
  const invite = () => setInviting('form')
  return (
    <Group>
      {shown.map((m) => {
        const who = m.name || m.email
        const me = m.userId === myId
        const managed = !me && mayManage(workspace.role, m.role)
        return (
          <div key={m.userId} style={{ viewTransitionName: `member-${m.userId}` }}>
            <Row
              lead={<Initials name={who} src={m.avatar} className={cn('size-8', m.disabled && 'opacity-50')} />}
              title={
                <Whole>
                  {who} {me && <span className="ml-1 font-normal text-fg-muted">you</span>}
                </Whole>
              }
              note={same.has(m.name) && m.email}
              value={m.disabled ? 'Disabled' : roleLabel(m.role)}
              menuLabel={`More for ${who}`}
              menu={
                <>
                  <MenuFacts>
                    {[m.name && m.email, m.disabled && `${roleLabel(m.role)}, disabled by the identity provider`, `Joined ${relativeTime(m.joinedAt)}`, m.managed && 'Role given by a group']}
                  </MenuFacts>
                  {managed && (
                    <>
                      {rolesFor(workspace.role)
                        .toReversed()
                        .map((r) => (
                          <MenuItem key={r.role} onSelect={() => r.role !== m.role && setRole.mutate({ userId: m.userId, role: r.role })}>
                            <span className="flex-1">{r.label}</span>
                            {r.role === m.role && <Check className="size-4 shrink-0 text-fg-muted" aria-label="Current role" />}
                          </MenuItem>
                        ))}
                      <MenuSeparator />
                    </>
                  )}
                  <MenuItem icon={<Copy />} onSelect={() => void copyText(m.email, 'Email')}>
                    Copy Email
                  </MenuItem>
                  {me ? (
                    <MenuItem
                      danger
                      icon={<LogOut />}
                      disabled={m.role === 'owner' && onlyOwner}
                      hint={m.role === 'owner' && onlyOwner ? 'You are its only owner' : undefined}
                      onSelect={() => setRemoving(m)}
                    >
                      Leave Workspace…
                    </MenuItem>
                  ) : (
                    managed && (
                      <MenuItem danger icon={<UserMinus />} onSelect={() => setRemoving(m)}>
                        Remove…
                      </MenuItem>
                    )
                  )}
                </>
              }
            />
          </div>
        )
      })}
      {shown.length < members.length && (
        <ActionRow
          icon={
            <Lead>
              <ChevronDown />
            </Lead>
          }
          onPress={() => setAll(true)}
        >
          Show {members.length - shown.length} More
        </ActionRow>
      )}
      {invites.map((i) => (
        <div key={i.id} style={{ viewTransitionName: `invite-${i.id}` }} className={cn(fresh === i.id && 'animate-row-fresh')}>
          <Row
            lead={
              <Lead>
                <Mail className="text-fg-muted" />
              </Lead>
            }
            title={<Whole>{i.email}</Whole>}
            value={<span className="max-sm:sr-only">Invited</span>}
            menuLabel={`More for ${i.email}`}
            menu={
              <>
                <MenuFacts>
                  {[`As ${roleLabel(i.role).toLowerCase()}${i.invitedBy ? `, by ${i.invitedBy}` : ''}`, `Invited ${relativeTime(i.createdAt)}`, `Ends ${relativeTime(i.expiresAt)}`]}
                </MenuFacts>
                <MenuItem icon={<Link2 />} onSelect={() => inviteAgain.mutate(i)}>
                  New Link
                </MenuItem>
                <MenuItem danger icon={<X />} onSelect={() => revoke.mutate(i.id)}>
                  Revoke
                </MenuItem>
              </>
            }
          />
        </div>
      ))}
      {manages &&
        (members.length === 1 && invites.length === 0 ? (
          <EmptyRow
            action={
              <Button variant="primary" size="sm" onClick={invite}>
                Invite People
              </Button>
            }
          >
            Nobody else yet
          </EmptyRow>
        ) : (
          <ActionRow
            icon={
              <Lead>
                <Plus />
              </Lead>
            }
            onPress={invite}
          >
            Invite People
          </ActionRow>
        ))}

      <InviteDialog show={inviting} workspace={workspace} onSent={invited} onClose={() => setInviting(undefined)} />
      <ConfirmDialog
        open={removing !== undefined}
        onOpenChange={(o) => !o && setRemoving(undefined)}
        title={leaving ? `Leave ${workspace.name}?` : `Remove ${asked?.name || asked?.email}?`}
        description={leaving ? 'Its projects leave your list. An owner or an admin can invite you back.' : `They lose access to ${workspace.name} at once. Their account stays, and they can be invited again.`}
        confirmLabel={leaving ? 'Leave' : 'Remove'}
        danger
        loading={remove.isPending}
        onConfirm={() => removing && remove.mutate(removing.userId)}
      />
    </Group>
  )
}

/** An icon in the width of a picture, so that every row's words start at the same place. */
function Lead({ children }: { children: ReactNode }) {
  return (
    <span aria-hidden className="flex w-8 shrink-0 justify-center [&>svg]:size-5">
      {children}
    </span>
  )
}
