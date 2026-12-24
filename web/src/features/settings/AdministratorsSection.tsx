import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Copy, Plus, UserMinus } from 'lucide-react'
import { useState } from 'react'
import { ActionRow, EmptyRow, Group, Initials, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Form } from '@/components/ui/Form'
import { FormError } from '@/components/ui/FormError'
import { MenuItem } from '@/components/ui/Menu'
import { OptionList } from '@/components/ui/PickList'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { Unread } from '@/components/Unread'
import { api } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { cn } from '@/lib/cn'
import { useDialog } from '@/lib/dialog'
import { noIdentity } from '@/lib/identity'
import { administratorsQuery, keys, meQuery } from '@/lib/queries'
import { useRowsLastTime } from '@/lib/rowsLastTime'
import type { InstallationPerson } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import { Identity } from './Identity'
import { MenuFacts } from './MenuFacts'
import { Whole } from './Whole'

/** Settings → People → Administrators (ADR 0128): who administers the installation. */
export function AdministratorsSection() {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const myId = useQuery(meQuery).data?.user.id
  const list = useQuery(administratorsQuery)
  const failure = useFailure(list)
  const adding = useDialog()
  const removing = useDialog<InstallationPerson>()
  const lastTime = useRowsLastTime('administrators', list.data && list.data.administrators.length + 1, 2)
  const remove = useMutation({
    mutationFn: (userId: string) => api.removeAdministrator(userId),
    onSuccess: async (_r, userId) => {
      removing.close()
      if (userId !== myId) return qc.invalidateQueries({ queryKey: keys.administrators })
      // The page is not theirs any more.
      await navigate({ to: '/settings/$pane', params: { pane: 'people' } })
      await qc.invalidateQueries({ queryKey: keys.me })
    },
  })
  if (failure)
    return (
      <Group>
        <Unread title="Administrators" error={failure} onRetry={list.refetch} />
      </Group>
    )
  if (!list.data) return <SkeletonRows rows={lastTime} mark />

  const { administrators, people } = list.data
  const asked = removing.item
  const mine = asked?.userId === myId
  return (
    <Group>
      {administrators.map((p) => {
        const who = p.name || p.email
        return (
          <Row
            key={p.userId}
            lead={<Initials name={who} src={p.avatar} className={cn('size-8', p.disabled && 'opacity-50')} />}
            title={
              <Whole>
                {who} {p.userId === myId && <span className="ml-1 font-normal text-fg-muted">you</span>}
              </Whole>
            }
            note={p.name && p.email}
            value={p.disabled && 'Disabled'}
            menuLabel={`More for ${who}`}
            menu={
              <>
                {p.disabled && <MenuFacts>{['Disabled by the identity provider']}</MenuFacts>}
                <MenuItem icon={<Copy />} onSelect={() => void copyText(p.email, 'Email')}>
                  Copy Email
                </MenuItem>
                <MenuItem
                  danger
                  icon={<UserMinus />}
                  disabled={p.needed}
                  hint={p.needed ? (administrators.length === 1 ? 'The only administrator' : 'Nobody else has a password or a passkey') : undefined}
                  onSelect={() => removing.show(p)}
                >
                  Remove as Administrator…
                </MenuItem>
              </>
            }
          />
        )
      })}
      {people.length ? (
        <ActionRow
          icon={
            <span aria-hidden className="flex w-8 shrink-0 justify-center [&>svg]:size-5">
              <Plus />
            </span>
          }
          onPress={() => adding.show()}
        >
          Add Administrator…
        </ActionRow>
      ) : (
        <EmptyRow>Everybody else needs an account first: invite them under People</EmptyRow>
      )}

      <DialogRoot open={adding.open} onOpenChange={(o) => !o && adding.close()}>
        <DialogContent title="Add Administrator" description="An administrator can do everything on every server of this installation, and add and remove other administrators.">
          <AddForm key={adding.key} people={people} onDone={adding.close} />
        </DialogContent>
      </DialogRoot>
      <ConfirmDialog
        open={removing.open}
        onOpenChange={(o) => !o && removing.close()}
        title={mine ? 'Stop Being an Administrator?' : `Remove ${asked?.name || asked?.email} as Administrator?`}
        description={
          mine
            ? 'You lose the servers and the installation’s settings at once. Your account and your workspaces stay. Another administrator can add you again.'
            : 'They lose the servers and the installation’s settings at once. Their account and their workspaces stay.'
        }
        confirmLabel="Remove"
        danger
        loading={remove.isPending}
        onConfirm={() => asked && remove.mutate(asked.userId)}
      />
    </Group>
  )
}

function AddForm({ people, onDone }: { people: InstallationPerson[]; onDone: () => void }) {
  const qc = useQueryClient()
  const [who, setWho] = useState(people.length === 1 ? people[0].userId : undefined)
  const [id, setId] = useState(noIdentity)
  const add = useMutation({
    mutationFn: async (userId: string) => {
      await api.addAdministrator(userId, id)
      await qc.invalidateQueries({ queryKey: keys.administrators })
    },
    meta: { silent: true }, // shown in the form
    onSuccess: onDone,
  })
  return (
    <Form className="flex flex-col gap-5" onSend={() => who && add.mutate(who)}>
      <OptionList label="Person" value={who} onChange={setWho} options={people.map((p) => ({ value: p.userId, title: p.name || p.email, kind: p.name && p.email }))} />
      <Identity value={id} onChange={setId} />
      <FormError error={add.error} />
      <DialogFooter>
        <DialogCancel onClick={onDone} />
        <Button type="submit" variant="primary" disabled={!who} loading={add.isPending}>
          Add
        </Button>
      </DialogFooter>
    </Form>
  )
}
