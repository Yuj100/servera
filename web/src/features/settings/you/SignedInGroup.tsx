import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronDown, Laptop, LogOut, Plus, Smartphone, Tablet } from 'lucide-react'
import { useCallback, useMemo, useState } from 'react'
import { ActionRow, Group, Row } from '@/components/Pane'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { MenuItem } from '@/components/ui/Menu'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { Tooltip } from '@/components/ui/Tooltip'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { absoluteTime, pluralize, relativeTime } from '@/lib/format'
import { useFresh, withViewTransition } from '@/lib/motion'
import { keys, meQuery } from '@/lib/queries'
import type { AccountSecurity, Device } from '@/lib/types'
import { MenuFacts } from '../MenuFacts'
import { Whole } from '../Whole'
import { ConnectAppDialog } from './ConnectAppDialog'
import { signedIn, type SignedIn } from './signedIn'

const FIRST = 5
const SHAPES = { laptop: Laptop, tablet: Tablet, phone: Smartphone }

/** Every browser and app signed in as you: this one first, each with its Sign Out. */
export function SignedInGroup() {
  const qc = useQueryClient()
  const security = useQuery({ queryKey: keys.accountSecurity, queryFn: api.accountSecurity })
  const devices = useQuery({ queryKey: keys.devices, queryFn: api.devices })
  // A private installation (ADR 0099) answers on its own computer only: a phone would not find it.
  const isPrivate = useQuery(meQuery).data?.door === 'none'
  const [all, setAll] = useState(false)
  const [connecting, setConnecting] = useState(false)
  const [asking, setAsking] = useState(false)
  const [fresh, markFresh] = useFresh(2400)

  const list = useMemo(() => signedIn(security.data?.sessions ?? [], devices.data ?? []), [security.data, devices.data])
  const others = list.filter((x) => !x.current)

  const drop = (gone: (x: { id: string; current?: boolean }) => boolean) =>
    withViewTransition(() => {
      qc.setQueryData<AccountSecurity>(keys.accountSecurity, (d) => d && { ...d, sessions: d.sessions.filter((s) => !gone(s)) })
      qc.setQueryData<Device[]>(keys.devices, (d) => d?.filter((x) => !gone(x)))
    })
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: keys.accountSecurity })
    void qc.invalidateQueries({ queryKey: keys.devices })
  }
  const end = useMutation({
    mutationFn: (x: SignedIn) => (x.via === 'app' ? api.revokeDevice(x.id) : api.endSession(x.id)),
    onSuccess: (_r, x) => drop((o) => o.id === x.id),
    onSettled: refresh,
  })
  const endOthers = useMutation({
    mutationFn: async () => {
      await api.endSession('others')
      for (const d of devices.data ?? []) await api.revokeDevice(d.id)
    },
    onSuccess: () => {
      setAsking(false)
      drop((x) => !x.current)
    },
    onSettled: refresh,
  })
  const connected = useCallback(
    (d: Device) => {
      setConnecting(false)
      markFresh(d.id)
    },
    [markFresh],
  )

  const title = 'Where you are signed in'
  if (security.isPending || devices.isPending)
    return (
      <section>
        <h2 className="mb-2.5 flex min-h-8 items-center px-1 text-subtitle font-semibold tracking-[-0.01em]">{title}</h2>
        <SkeletonRows rows={3} mark />
      </section>
    )
  const failed = security.isError ? security : devices.isError ? devices : undefined
  const shown = all || list.length <= FIRST + 1 ? list : list.slice(0, FIRST)
  const connect = (
    <ActionRow icon={<Plus />} disabled={isPrivate} onPress={() => setConnecting(true)}>
      Connect iPhone or Mac
    </ActionRow>
  )
  return (
    <Group title={title}>
      {failed && (
        <div className="px-5 py-3.5">
          <ErrorState message={errorMessage(failed.error)} onRetry={() => void failed.refetch()} />
        </div>
      )}
      {shown.map((x) => {
        const Shape = SHAPES[x.shape]
        return (
          <div key={x.id} style={{ viewTransitionName: `signed-in-${x.id}` }} className={cn(fresh === x.id && 'animate-row-fresh')}>
            <Row
              lead={<Shape className="size-5 text-fg-muted" aria-hidden />}
              title={<Whole title={x.raw}>{x.name}</Whole>}
              value={
                x.current ? (
                  'This device'
                ) : end.isPending && end.variables?.id === x.id ? (
                  'Signing out…'
                ) : x.lastSeen ? (
                  <span title={`Last seen ${absoluteTime(x.lastSeen)}`}>{relativeTime(x.lastSeen)}</span>
                ) : (
                  'Not used yet'
                )
              }
              menuLabel={`More for ${x.name}`}
              menu={
                <>
                  <MenuFacts>{x.facts}</MenuFacts>
                  {x.current ? (
                    <MenuItem icon={<LogOut />} disabled={others.length === 0} onSelect={() => setAsking(true)}>
                      Sign Out Everywhere Else…
                    </MenuItem>
                  ) : (
                    <MenuItem icon={<LogOut />} onSelect={() => end.mutate(x)}>
                      Sign Out
                    </MenuItem>
                  )}
                </>
              }
            />
          </div>
        )
      })}
      {shown.length < list.length && (
        <ActionRow icon={<ChevronDown />} onPress={() => setAll(true)}>
          Show {list.length - shown.length} More
        </ActionRow>
      )}
      {isPrivate ? (
        <Tooltip content="An app can connect once this installation is published.">
          <div>{connect}</div>
        </Tooltip>
      ) : (
        connect
      )}

      <ConnectAppDialog open={connecting} onOpenChange={setConnecting} onConnected={connected} />
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        title="Sign Out Everywhere Else?"
        description={`${pluralize(others.length, 'other browser or app is', 'other browsers and apps are')} signed out. Agents and tokens keep working.`}
        confirmLabel="Sign Out"
        loading={endOthers.isPending}
        onConfirm={() => endOthers.mutate()}
      />
    </Group>
  )
}
