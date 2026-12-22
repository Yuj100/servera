import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Pause, Pencil, Play, Plus, Send, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { ActionRow, EmptyRow, Group, Groups, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Done } from '@/components/ui/DoneButton'
import { PageError } from '@/components/ui/EmptyState'
import { MenuItem, MenuSeparator } from '@/components/ui/Menu'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { plainError, pluralize } from '@/lib/format'
import { useFlash, useFresh, withViewTransition } from '@/lib/motion'
import { keys } from '@/lib/queries'
import type { NotificationChannel, NotificationSettings } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import { AddressRow } from './AddressRow'
import { NameLine } from './NameLine'
import { AddChannel, EditChannel } from './notifications/ChannelDialog'
import { ChannelMark } from './notifications/ChannelMark'
import { inOneLine, scopeOf } from './notifications/kinds'
import { SmtpDialog } from './notifications/SmtpDialog'

const key = keys.notifications

/** Settings → Notifications: where problems are told, and the email server that emails go through. */
export function NotificationsSection() {
  const qc = useQueryClient()
  const data = useQuery({ queryKey: key, queryFn: api.notifications, refetchInterval: 60_000 })
  const refresh = () => qc.invalidateQueries({ queryKey: key })
  // The dialog: closed, adding (null) or changing a channel. Each opening mounts a fresh one.
  const [dialog, setDialog] = useState<{ open: boolean; channel: NotificationChannel | null; n: number }>({ open: false, channel: null, n: 0 })
  const openDialog = (channel: NotificationChannel | null) => setDialog((x) => ({ open: true, channel, n: x.n + 1 }))
  const [smtpOpen, setSmtpOpen] = useState(false)
  const [deleting, setDeleting] = useState<NotificationChannel | null>(null)
  const [fresh, markFresh] = useFresh(2400)
  const del = useMutation({
    mutationFn: api.deleteNotificationChannel,
    // The row leaves in place (a view transition) before the list is fetched again.
    onSuccess: (_r, id) => {
      setDeleting(null)
      withViewTransition(() => qc.setQueryData<NotificationSettings>(key, (d) => (d ? { ...d, channels: d.channels.filter((c) => c.id !== id) } : d)))
      void refresh()
    },
  })

  const failure = useFailure(data)
  if (failure) return <PageError message={errorMessage(failure)} onRetry={() => void data.refetch()} />
  if (!data.data) return <SkeletonRows rows={3} mark />
  const d = data.data

  const add = () => openDialog(null)
  const form = {
    open: dialog.open,
    onOpenChange: (open: boolean) => setDialog((x) => ({ ...x, open })),
    settings: d,
    onSaved: (c: NotificationChannel) => {
      // Its row stands there the moment the dialog goes, and not only once the list is fetched again.
      qc.setQueryData<NotificationSettings>(key, (d) => (d ? { ...d, channels: d.channels.some((x) => x.id === c.id) ? d.channels.map((x) => (x.id === c.id ? c : x)) : [...d.channels, c] } : d))
      markFresh(c.id)
      void refresh()
    },
  }
  return (
    <Groups>
      <Group>
        {d.channels.map((c) => (
          <ChannelRow key={c.id} c={c} d={d} fresh={fresh === c.id} onChanged={refresh} onEdit={() => openDialog(c)} onDelete={() => setDeleting(c)} />
        ))}
        {d.channels.length === 0 ? (
          <EmptyRow
            action={
              <Button variant="primary" size="sm" onClick={add}>
                Add Channel
              </Button>
            }
          >
            No one is told about problems yet
          </EmptyRow>
        ) : (
          <ActionRow icon={<Plus />} onPress={add}>
            Add Channel
          </ActionRow>
        )}
      </Group>
      <Group>
        {d.smtp.configured ? (
          <AddressRow title="Email server" address={d.smtp.host ?? ''} onPress={() => setSmtpOpen(true)} />
        ) : (
          <Row title="Email server" value="Not set up" onPress={() => setSmtpOpen(true)} />
        )}
      </Group>

      {dialog.channel ? <EditChannel key={dialog.n} {...form} channel={dialog.channel} /> : <AddChannel key={dialog.n} {...form} />}
      <SmtpDialog open={smtpOpen} onOpenChange={setSmtpOpen} smtp={d.smtp} />
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(o) => !o && setDeleting(null)}
        title={`Delete ${deleting?.name ?? 'channel'}?`}
        description="Servera stops sending alerts there. To stop only for a while, pause it instead."
        confirmLabel="Delete Channel"
        danger
        loading={del.isPending}
        onConfirm={() => deleting && del.mutate(deleting.id)}
      />
    </Groups>
  )
}

/** Where problems are told: its mark and name, and words only when it is paused or could not be reached. */
function ChannelRow({
  c,
  d,
  fresh,
  onChanged,
  onEdit,
  onDelete,
}: {
  c: NotificationChannel
  d: NotificationSettings
  fresh: boolean
  onChanged: () => Promise<void>
  onEdit: () => void
  onDelete: () => void
}) {
  const scope = scopeOf(c.events, d)
  const update = useMutation({
    mutationFn: (input: Parameters<typeof api.updateNotificationChannel>[1]) => api.updateNotificationChannel(c.id, input),
    onSuccess: onChanged,
  })
  const [sent, flashSent] = useFlash(2400)
  const test = useMutation({
    mutationFn: () => api.testNotificationChannel(c.id),
    // It is on its way until the row says how it went.
    onSuccess: (r) => {
      if (!r.error) flashSent()
      return onChanged()
    },
  })
  const told = { problems: undefined, all: 'Everything', servers: 'Servers only', some: pluralize(c.events.length, 'event') }[scope]
  const now = test.isPending ? (
    'Sending…'
  ) : sent ? (
    <span className="flex">
      <Done>Delivered</Done>
    </span>
  ) : c.enabled ? (
    told
  ) : (
    'Paused'
  )
  return (
    <div style={{ viewTransitionName: `channel-${c.id}` }} className={cn(fresh && 'animate-row-fresh')}>
      <Row
        lead={<ChannelMark kind={c.kind} className={cn('size-5', !c.enabled && 'opacity-50')} />}
        title={<NameLine name={c.name} value={now} />}
        note={
          c.enabled &&
          c.lastError && (
            // Said again after a test, also when it is what stood there before.
            <span key={test.isSuccess ? test.submittedAt : 0} className="block animate-fade-in">
              {problemLine(c)}
            </span>
          )
        }
        tone="danger"
        menuLabel={`More for ${c.name}`}
        menu={
          <>
            <MenuItem icon={<Send />} disabled={!c.enabled} onSelect={() => test.mutate()}>
              Send a Test
            </MenuItem>
            <MenuItem icon={<Pencil />} onSelect={onEdit}>
              Edit…
            </MenuItem>
            <MenuItem icon={c.enabled ? <Pause /> : <Play />} onSelect={() => update.mutate({ enabled: !c.enabled })}>
              {c.enabled ? 'Pause' : 'Resume'}
            </MenuItem>
            <MenuSeparator />
            <MenuItem danger icon={<Trash2 />} onSelect={onDelete}>
              Delete…
            </MenuItem>
          </>
        }
      />
    </div>
  )
}

/** A failing channel's problem in one line: what went wrong, then what to do. */
function problemLine(c: NotificationChannel): string {
  return c.lastProblem ? inOneLine(c.lastProblem) : plainError(c.lastError)
}
