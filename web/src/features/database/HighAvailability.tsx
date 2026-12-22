import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate, type LinkProps } from '@tanstack/react-router'
import { ArrowUpRight, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { Group, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CodeBlock } from '@/components/ui/CopyField'
import { DialogClose, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Switch } from '@/components/ui/Input'
import { MenuItem, MenuSeparator } from '@/components/ui/Menu'
import { Skeleton } from '@/components/ui/Skeleton'
import { Spinner } from '@/components/ui/Spinner'
import { Steps } from '@/components/ui/Steps'
import { Tooltip } from '@/components/ui/Tooltip'
import { api, errorMessage } from '@/lib/api'
import { keys, useIsAdmin } from '@/lib/queries'
import type { StandbyStatus, TakeoverView } from '@/lib/types'
import type { ServiceContext } from '../service/ServicePage'
import { sentence } from './format'
import { standbySays, takeoverSays, votersOf } from './standby'
import { useStandby } from './useStandby'

/** The database's server is lost, and its standby can become the database: said first, and alone. */
export function PrimaryLost({ ctx }: { ctx: ServiceContext }) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const qc = useQueryClient()
  const admin = useIsAdmin()
  const { data: s } = useStandby(ctx)
  const [asking, setAsking] = useState(false)
  const promote = useMutation({
    mutationFn: () => api.promoteStandby(service.id, envId, service.name),
    onSuccess: () => {
      setAsking(false)
      void qc.invalidateQueries({ queryKey: keys.standby(service.id, envId) })
      void qc.invalidateQueries({ queryKey: keys.projectCanvases(ctx.projectId) })
    },
  })
  if (!s?.primaryLost) return null
  const lost = s.primaryNode ?? 'Its server'
  const standby = s.node ?? 'another server'
  const alone = s.takeover?.automatic && s.takeover.fresh && s.takeover.mode === 'sync'
  return (
    <Group>
      <Row
        title={<span className="whitespace-normal">{lost} is lost</span>}
        note={alone ? `The standby on ${standby} takes over by itself once most servers agree.` : `The standby on ${standby} can take over.`}
        tone="danger"
      >
        {admin && (
          <Button size="sm" variant="danger" onClick={() => setAsking(true)}>
            Take Over…
          </Button>
        )}
      </Row>
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        title={`Is ${lost} really off?`}
        description={`The standby on ${standby} becomes ${service.name}, with its name, address and variables. If ${lost} still runs somewhere, cut off, what it writes there is lost.`}
        confirmLabel="Take Over"
        confirmText={service.name}
        danger
        loading={promote.isPending}
        onConfirm={() => promote.mutate()}
      />
    </Group>
  )
}

/** A copy of a Postgres on another server that follows it (ADR 0032), and whether it takes over by itself. */
export function AvailabilityRows({ ctx }: { ctx: ServiceContext }) {
  const { service } = ctx.node
  const admin = useIsAdmin()
  const status = useStandby(ctx)
  if (service.standbyOf) {
    const of = ctx.allServices.find((n) => n.service.id === service.standbyOf)?.service
    return <Row title="Standby of" value={of?.name ?? 'another database'} to={of && opens(of.id)} />
  }
  const s = status.data
  if (!s) {
    if (!status.isError) return <Row title="Standby" value={<Skeleton className="h-3 w-24 animate-appear" />} />
    return (
      <Row title="Standby" note={errorMessage(status.error)} tone="danger">
        <Button size="sm" onClick={() => void status.refetch()}>
          Try Again
        </Button>
      </Row>
    )
  }
  return (
    <>
      {s.state === 'none' ? <NoStandby ctx={ctx} s={s} admin={admin} /> : <Standby ctx={ctx} s={s} admin={admin} />}
      {s.takeover && (s.state !== 'none' || s.takeover.automatic) && <Takeover ctx={ctx} s={s} t={s.takeover} admin={admin} />}
      {s.previous.map((p) => (
        <LeftBehind key={p.docker} {...p} />
      ))}
    </>
  )
}

/** Another service of the project, on the same place. */
const opens = (id: string): LinkProps => ({ to: '.', search: (prev: Record<string, unknown>) => ({ ...prev, service: id }) })

function NoStandby({ ctx, s, admin }: { ctx: ServiceContext; s: StandbyStatus; admin: boolean }) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const qc = useQueryClient()
  const [open, setOpen] = useState(false)
  const add = useMutation({
    mutationFn: () => api.addStandby(service.id, envId),
    meta: { silent: true },
    onSuccess: (now) => {
      setOpen(false)
      qc.setQueryData(keys.standby(service.id, envId), now)
      void qc.invalidateQueries({ queryKey: keys.projectCanvases(ctx.projectId) })
    },
  })
  if (!admin) return <Row title="Standby" value="None" />
  // The one thing it takes: another server.
  if (!s.canAdd && s.reason?.includes('second server')) return <Row title="Standby" value="Needs a second server" to={{ to: '/servers' }} />
  if (!s.canAdd && s.reason?.includes('must be running')) return <Row title="Standby" value="Needs a running database" />
  return (
    <>
      <Row title="Standby" value={s.canAdd ? undefined : 'None'} note={!s.canAdd && s.reason ? `${sentence(s.reason)}.` : undefined}>
        {s.canAdd && (
          <Button size="sm" onClick={() => setOpen(true)}>
            Add…
          </Button>
        )}
      </Row>
      <DialogRoot
        open={open}
        onOpenChange={(o) => {
          setOpen(o)
          add.reset()
        }}
      >
        <DialogContent title="Add Standby">
          <div className="flex flex-col gap-6">
            <Steps>
              {[
                `${service.name} is copied to another server while it runs, and takes the same memory and disk there.`,
                'The copy follows it: each write waits until both have it.',
                'If this server is lost, the copy takes over with nothing lost.',
              ]}
            </Steps>
            {add.error && <ErrorState message={errorMessage(add.error)} />}
          </div>
          <DialogFooter>
            <DialogClose asChild>
              <Button>Cancel</Button>
            </DialogClose>
            <Button variant="primary" loading={add.isPending} onClick={() => add.mutate()}>
              Add Standby
            </Button>
          </DialogFooter>
        </DialogContent>
      </DialogRoot>
    </>
  )
}

function Standby({ ctx, s, admin }: { ctx: ServiceContext; s: StandbyStatus; admin: boolean }) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const qc = useQueryClient()
  const [asking, setAsking] = useState(false)
  const says = standbySays(s)
  const remove = useMutation({
    mutationFn: () => api.removeStandby(service.id, envId),
    onSuccess: (now) => {
      setAsking(false)
      qc.setQueryData(keys.standby(service.id, envId), now)
      void qc.invalidateQueries({ queryKey: keys.projectCanvases(ctx.projectId) })
    },
  })
  return (
    <>
      <Row
        title="Standby"
        value={
          <span className="flex items-center gap-2">
            {says.busy && <Spinner className="size-3.5" />}
            {says.value}
          </span>
        }
        note={says.problem}
        tone="danger"
        menuLabel="More about the standby"
        menu={
          <>
            {s.standby && <OpenStandby id={s.standby.id} />}
            {admin && (
              <>
                <MenuSeparator />
                <MenuItem icon={<Trash2 />} danger onSelect={() => setAsking(true)}>
                  Remove Standby…
                </MenuItem>
              </>
            )}
          </>
        }
      />
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        title={`Remove the standby of ${service.name}?`}
        description="Its copy is deleted. A new one copies the database again."
        confirmLabel="Remove"
        danger
        loading={remove.isPending}
        onConfirm={() => remove.mutate()}
      />
    </>
  )
}

function OpenStandby({ id }: { id: string }) {
  const navigate = useNavigate()
  return (
    <MenuItem icon={<ArrowUpRight />} onSelect={() => void navigate(opens(id))}>
      Open Standby
    </MenuItem>
  )
}

/** Automatic takeover: a majority of the servers decides, and nothing acknowledged is lost. */
function Takeover({ ctx, s, t, admin }: { ctx: ServiceContext; s: StandbyStatus; t: TakeoverView; admin: boolean }) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const qc = useQueryClient()
  const [asking, setAsking] = useState(false)
  const set = useMutation({
    mutationFn: (automatic: boolean) => api.setTakeover(service.id, envId, automatic),
    meta: { silent: true },
    onSuccess: (now) => qc.setQueryData(keys.standby(service.id, envId), now),
    onSettled: () => setAsking(false),
  })
  const { dataUpdatedAt } = useStandby(ctx)
  const voters = votersOf(t)
  const says = takeoverSays(t, dataUpdatedAt)
  const turningOn = set.isPending && set.variables
  const note = set.error
    ? { note: errorMessage(set.error), tone: 'danger' as const }
    : turningOn
      ? { note: 'Asking the servers to vote, which takes up to a minute.' }
      : says && { note: says.text, tone: says.warning ? ('warning' as const) : undefined }
  const name = 'Take over automatically'
  return (
    <>
      <Row
        title={
          voters ? (
            <Tooltip content={voters}>
              <span>{name}</span>
            </Tooltip>
          ) : (
            name
          )
        }
        value={admin ? undefined : t.automatic ? 'On' : 'Off'}
        {...note}
      >
        {admin && (
          <>
            {turningOn && <Spinner className="size-3.5" label="Turning on" />}
            <Switch label={name} checked={t.automatic || !!turningOn} disabled={set.isPending || (!t.automatic && !t.available)} onChange={(on) => (on ? set.mutate(true) : setAsking(true))} />
          </>
        )}
      </Row>
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        title="Turn automatic takeover off?"
        description={`If ${s.primaryNode ?? 'its server'} is lost, ${service.name} stays down until someone confirms the takeover.`}
        confirmLabel="Turn Off"
        loading={set.isPending}
        onConfirm={() => set.mutate(false)}
      />
    </>
  )
}

/** The data on a server the database left. Only a hand on that server can delete it. */
function LeftBehind({ name, node, docker }: StandbyStatus['previous'][number]) {
  const [open, setOpen] = useState(false)
  const on = node || 'a lost server'
  return (
    <>
      <Row title={<span className="whitespace-normal">Old data on {on}</span>} value={name} onPress={() => setOpen(true)} />
      <DialogRoot open={open} onOpenChange={setOpen}>
        <DialogContent title={`Old Data on ${on}`} description="A takeover left it there, in case something is missing. When nothing is, delete it on that server:">
          <CodeBlock title="Terminal" code={`docker volume rm ${docker}`} wrap />
        </DialogContent>
      </DialogRoot>
    </>
  )
}

export function HighAvailabilitySetting({ ctx }: { ctx: ServiceContext }) {
  return (
    <>
      <PrimaryLost ctx={ctx} />
      <Group>
        <AvailabilityRows ctx={ctx} />
      </Group>
    </>
  )
}
