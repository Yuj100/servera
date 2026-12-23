import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useRef, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { Choice, Choices } from '@/components/ui/Choice'
import { CodeBlock } from '@/components/ui/CopyField'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { DialogStep } from '@/components/ui/DialogStep'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { Form } from '@/components/ui/Form'
import { Field, Input } from '@/components/ui/Input'
import { api, ApiError, errorMessage } from '@/lib/api'
import { keys, meQuery, useNodes } from '@/lib/queries'
import type { ClusterNode, NodeJoin } from '@/lib/types'
import { MOVE_HOME } from './home'
import { nextName } from './node'
import { useServers } from './servers'

const MAC_APP = 'https://github.com/servera-build/ios/releases/latest/download/Servera.dmg'

type Kind = 'server' | 'computer' | 'mac'
const KINDS: Array<{ id: Kind; title: string; text: string }> = [
  { id: 'server', title: 'Server', text: 'In a data center, with a public address' },
  { id: 'computer', title: 'Computer', text: 'At home or in an office, behind a router' },
  { id: 'mac', title: 'Mac', text: 'The one you use, without a terminal' },
]

/**
 * An installation without a public address of its own, on somebody's computer, connects to the server
 * instead (ADR 0115): it has to know where that is.
 */
const dials = (door: string | undefined) => door === 'none' || door === 'cloudflare'

const ipv4 = /^(\d{1,3}\.){3}\d{1,3}$/

/**
 * Add Server: what it is and its name, then one command to run on it. The dialog sees it arrive and
 * says so. A Mac is added from its own app, which needs no command.
 */
export function AddServerDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  // Each opening is a new one: a command is shown once.
  const [opening, setOpening] = useState({ open, n: 0 })
  if (open !== opening.open) setOpening({ open, n: open ? opening.n + 1 : opening.n })
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <AddServer key={opening.n} close={() => onOpenChange(false)} />
    </DialogRoot>
  )
}

const nameTaken = (err: unknown) => err instanceof ApiError && err.status === 409
const whyNot = (err: unknown) => (nameTaken(err) ? 'Another server has this name' : errorMessage(err))

function AddServer({ close }: { close: () => void }) {
  const servers = useServers()
  const names = (servers.list ?? []).map((n) => n.name)
  const [address, setAddress] = useState('')
  const [kind, setKind] = useState<Kind>('server')
  const door = useQuery(meQuery).data?.door
  const byAddress = dials(door) && kind === 'server'
  // One behind a router dials the home, which has to have an address for that.
  const onlyServer = dials(door) && !servers.list?.find((n) => n.controlPlane)?.meshEndpoint
  const [typed, setTyped] = useState<string | null>(null)
  const field = useRef<HTMLInputElement>(null)
  const name = typed ?? nextName(names)
  const qc = useQueryClient()
  const create = useMutation({
    mutationFn: () => api.createNode(name.trim(), byAddress ? { address: address.trim() } : { noPublicAddress: kind === 'computer' }),
    // The form shows a failure itself.
    meta: { silent: true },
    onSuccess: () => void qc.invalidateQueries({ queryKey: keys.nodes }),
    onError: (err) => nameTaken(err) && field.current?.select(),
  })

  if (create.data) return <JoinDialog join={create.data} close={close} />

  const naming = (
    <Field label="Name" htmlFor="server-name" wants={!name.trim() && 'Enter a name'} error={create.error && (!byAddress || nameTaken(create.error)) ? whyNot(create.error) : undefined}>
      <Input
        ref={field}
        id="server-name"
        maxLength={63}
        autoComplete="off"
        spellCheck={false}
        value={name}
        onFocus={(e) => e.currentTarget.select()}
        onChange={(e) => {
          setTyped(e.target.value)
          create.reset()
        }}
      />
    </Field>
  )

  const where = byAddress && (
    <Field
      label="Public IPv4 address"
      htmlFor="server-address"
      wants={!ipv4.test(address.trim()) && 'Enter its address, such as 203.0.113.10'}
      error={create.error && !nameTaken(create.error) ? errorMessage(create.error) : undefined}
    >
      <Input
        id="server-address"
        inputMode="decimal"
        autoComplete="off"
        spellCheck={false}
        placeholder="203.0.113.10"
        value={address}
        onChange={(e) => {
          setAddress(e.target.value)
          create.reset()
        }}
      />
    </Field>
  )

  if (onlyServer) {
    return (
      <DialogContent title="Add Server">
        <Form className="flex flex-col gap-5" onSend={() => create.mutate()}>
          {where}
          {naming}
          <DialogFooter>
            <DialogCancel onClick={close} />
            <Button type="submit" variant="primary" loading={create.isPending}>
              Add
            </Button>
          </DialogFooter>
        </Form>
      </DialogContent>
    )
  }

  return (
    <DialogContent title="Add Server" size="lg">
      <Form
        className="flex flex-col gap-5"
        onSend={() => kind !== 'mac' && create.mutate()}
      >
        <Choices label="What it is" className="grid gap-2 sm:grid-cols-3">
          {KINDS.map((k) => (
            <Choice
              key={k.id}
              on={kind === k.id}
              onSelect={() => {
                setKind(k.id)
                create.reset()
              }}
              title={k.title}
              text={k.text}
            />
          ))}
        </Choices>
        {kind === 'mac' ? (
          <p className="text-body leading-relaxed text-fg-muted">
            Open <span className="font-medium text-fg">Servera for Mac</span> on it, go to <span className="font-medium text-fg">Servers</span> and press{' '}
            <span className="font-medium text-fg">Use This Mac</span>.
          </p>
        ) : (
          <>
            {where}
            {naming}
          </>
        )}
        <DialogFooter>
          <DialogCancel onClick={close} />
          {kind === 'mac' ? (
            <Button variant="primary" onClick={() => window.location.assign(MAC_APP)}>
              Download Servera for Mac
            </Button>
          ) : (
            <Button type="submit" variant="primary" loading={create.isPending}>
              Add
            </Button>
          )}
        </DialogFooter>
      </Form>
    </DialogContent>
  )
}

/** The command that makes a machine this server, shown once; then that it has arrived. */
export function JoinDialog({
  join,
  close,
  here = false,
}: {
  join: NodeJoin
  close: () => void
  /** It is shown over its own page: there is nothing to open. */
  here?: boolean
}) {
  const navigate = useNavigate()
  const { id, name } = join.node
  const nodes = useNodes(3000).data
  const joined = nodes?.some((n) => n.id === id && n.online)
  // Joined to an installation nobody can reach, on somebody's computer, it is there for Servera to move to.
  const home = nodes?.find((n): n is ClusterNode => 'capacity' in n && n.controlPlane)
  const moves = dials(useQuery(meQuery).data?.door) && !!home && !home.meshEndpoint && join.node.public !== false
  return (
    <DialogContent
      size="lg"
      title={
        joined ? (
          <span role="status" className="flex items-center gap-2.5">
            <DrawnCheck className="size-5 shrink-0 text-success" />
            {name} Joined
          </span>
        ) : (
          `Run This on ${name}`
        )
      }
    >
      <DialogStep step={joined ? 'joined' : 'command'}>
        {!joined && (
          <>
            <JoinCommand join={join} />
            <p role="status" className="mt-4 flex items-center gap-2.5 text-body text-fg-muted">
              <span aria-hidden className="size-2 shrink-0 rounded-full bg-warning animate-pulse-dot" />
              Waiting for it to join
            </p>
          </>
        )}
        {joined && moves && <p className="text-body leading-relaxed text-fg-muted">Servera itself still runs on {home.name}. Move it here, then your projects, and {home.name} can be switched off.</p>}
        <DialogFooter>
          <DialogCancel onClick={close}>{!joined ? 'Done' : moves ? 'Not Now' : 'Close'}</DialogCancel>
          {joined && moves && (
            <Button
              variant="primary"
              onClick={() => {
                close()
                void navigate({ to: '/servers/$serverId', params: { serverId: id }, hash: MOVE_HOME })
              }}
            >
              Move Servera Here…
            </Button>
          )}
          {joined && !moves && !here && (
            <Button variant="primary" onClick={() => void navigate({ to: '/servers/$serverId', params: { serverId: id } })}>
              Open
            </Button>
          )}
        </DialogFooter>
      </DialogStep>
    </DialogContent>
  )
}

/** One command to copy, and what it needs; whoever shows it sees the machine arrive. */
export function JoinCommand({ join }: { join: NodeJoin }) {
  const { node } = join
  const byAddress = dials(useQuery(meQuery).data?.door)
  return (
    <div className="flex flex-col gap-4">
      <CodeBlock title="As root, on Ubuntu 24.04 or 26.04" code={join.joinCommand} wrap />
      <p className="text-caption leading-relaxed text-fg-muted">
        {node.public === false
          ? 'Its router needs nothing opened. What runs on it runs while it is on.'
          : byAddress
            ? 'Its firewall has to let in UDP 51820, and TCP 80 and 443.'
            : 'UDP 51820 has to be open to your other servers, and TCP 80 and 443 to the internet.'}{' '}
        The command is shown only now.
      </p>
    </div>
  )
}
