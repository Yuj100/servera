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
import type { NodeJoin } from '@/lib/types'
import { nextName } from './node'
import { useServers } from './servers'

const MAC_APP = 'https://github.com/servera-build/ios/releases/latest/download/Servera.dmg'

type Kind = 'server' | 'computer' | 'mac'
const KINDS: Array<{ id: Kind; title: string; text: string }> = [
  { id: 'server', title: 'Server', text: 'In a data center, with a public address' },
  { id: 'computer', title: 'Computer', text: 'At home or in an office, behind a router' },
  { id: 'mac', title: 'Mac', text: 'The one you use, without a terminal' },
]

/** Installations nothing can join: the server refuses it as well (ADR 0086, 0099). */
const alwaysAlone: Record<string, string> = {
  cloudflare: 'This Servera is reached through a Cloudflare Tunnel, and runs on one server for now.',
  none: 'This Servera is private, on this computer only. Other servers can join once it is published.',
}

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

const whyNot = (err: unknown) => (err instanceof ApiError && err.status === 409 ? 'Another server has this name' : errorMessage(err))

function AddServer({ close }: { close: () => void }) {
  const servers = useServers()
  const names = (servers.list ?? []).map((n) => n.name)
  const alone = alwaysAlone[useQuery(meQuery).data?.door ?? '']
  const [kind, setKind] = useState<Kind>('server')
  const [typed, setTyped] = useState<string | null>(null)
  const field = useRef<HTMLInputElement>(null)
  const name = typed ?? nextName(names)
  const qc = useQueryClient()
  const create = useMutation({
    mutationFn: () => api.createNode(name.trim(), kind === 'computer'),
    // The form shows a failure itself.
    meta: { silent: true },
    onSuccess: () => void qc.invalidateQueries({ queryKey: keys.nodes }),
    onError: () => field.current?.select(),
  })

  if (create.data) return <JoinDialog join={create.data} close={close} />

  if (alone) {
    return (
      <DialogContent title="Add Server" description={alone}>
        <DialogFooter>
          <DialogCancel onClick={close}>Close</DialogCancel>
        </DialogFooter>
      </DialogContent>
    )
  }

  return (
    <DialogContent title="Add Server" size="lg">
      <Form
        className="flex flex-col gap-5"
        onSend={() => {
        if (kind !== 'mac') create.mutate()
      }}
      >
        <Choices label="What it is" className="grid gap-2 sm:grid-cols-3">
          {KINDS.map((k) => (
            <Choice key={k.id} on={kind === k.id} onSelect={() => setKind(k.id)} title={k.title} text={k.text} />
          ))}
        </Choices>
        {kind === 'mac' ? (
          <p className="text-body leading-relaxed text-fg-muted">
            Open <span className="font-medium text-fg">Servera for Mac</span> on it, go to <span className="font-medium text-fg">Servers</span> and press{' '}
            <span className="font-medium text-fg">Use This Mac</span>.
          </p>
        ) : (
          <Field label="Name" htmlFor="server-name" wants={!name.trim() && 'Enter a name'} error={create.error ? whyNot(create.error) : undefined}>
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
  const joined = useNodes(3000).data?.some((n) => n.id === id && n.online)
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
        <DialogFooter>
          <DialogCancel onClick={close}>{joined ? 'Close' : 'Done'}</DialogCancel>
          {joined && !here && (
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
  return (
    <div className="flex flex-col gap-4">
      <CodeBlock title="As root, on Ubuntu 24.04 or 26.04" code={join.joinCommand} wrap />
      <p className="text-caption leading-relaxed text-fg-muted">
        {node.public === false
          ? 'Its router needs nothing opened. What runs on it runs while it is on.'
          : 'UDP 51820 has to be open to your other servers, and TCP 80 and 443 to the internet.'}{' '}
        The command is shown only now.
      </p>
    </div>
  )
}
