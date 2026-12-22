import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Copy, EthernetPort, Globe, Plus, Sparkles, Trash2 } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { Unread } from '@/components/Unread'
import { ActionMenu, Dot, EmptyRow, Group, Groups, Row, ShowMore } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { Field, Input } from '@/components/ui/Input'
import { MenuContent, MenuItem, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { cn } from '@/lib/cn'
import { useFresh, withViewTransition } from '@/lib/motion'
import { keys, useDomains, useTCPProxies } from '@/lib/queries'
import type { Domain, TCPProxy } from '@/lib/types'
import { asDomain, checkDomain, wholeNumber } from './checks'
import { DialogForm, NumberField } from './DialogForm'
import { DomainRow } from './DomainRow'
import { AddressRow, Anchor, NumberRow } from './fields'
import { Host } from './Host'
import { PublicAccess } from './PublicAccess'
import { useSettings } from './useSettings'

/** Where the service is reached: from the internet, and by the other services of its environment. */
export function Networking() {
  const { ctx, config } = useSettings()
  const { service } = ctx.node
  const database = service.kind === 'database'
  // Its name is one of them; others come with a compose file or a configuration file.
  const others = (config.networking.aliases ?? []).filter((a) => a && a !== service.slug)
  const inside = (
    <AddressRow
      id="private"
      title="Private address"
      hint={`The other services in ${ctx.environment.name} reach it here, and nothing outside does. “${service.slug}” is enough too.`}
      note={others.length > 0 && `Also ${others.join(', ')}`}
      address={`${service.slug}.servera.internal`}
    />
  )
  if (database) {
    return (
      <Group>
        <PublicAccess />
        {inside}
      </Group>
    )
  }
  return (
    <Groups>
      <Addresses />
      <Group>
        {inside}
        <NumberRow path="networking.port" hint="The port the app listens on. Automatic gives it a PORT variable to use." placeholder="Automatic" min={1} max={65535} />
      </Group>
    </Groups>
  )
}

/** So many of those that are well show at first; those that need a hand always do. */
const FIRST = 8

const portOf = (p: TCPProxy) => `${p.domain}:${p.publicPort}`

/** The public addresses of an app: its domains, then the ports it has on the internet. */
function Addresses() {
  const { ctx, canEdit, target } = useSettings()
  const { service } = ctx.node
  const env = ctx.environment.id
  const qc = useQueryClient()
  const domains = useDomains(service.id, env)
  const proxies = useTCPProxies(service.id, env)
  const [adding, setAdding] = useState<'domain' | 'tcp'>()
  const [removing, setRemoving] = useState<Domain | TCPProxy>()
  const [all, setAll] = useState(false)
  // The one an address led to stays unfolded.
  const [led, setLed] = useState(target)
  if (target && target !== led) setLed(target)
  const [fresh, markFresh] = useFresh(2400)
  const added = (id: string) => {
    markFresh(id)
    refresh()
  }
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: keys.domains(service.id, env) })
    void qc.invalidateQueries({ queryKey: keys.tcpProxies(service.id, env) })
    void qc.invalidateQueries({ queryKey: keys.canvas(ctx.projectId, env) })
  }
  const show = (d: Domain) => {
    qc.setQueryData<Domain[]>(keys.domains(service.id, env), (list) => (list?.some((x) => x.id === d.id) ? list : [...(list ?? []), d]))
    added(d.id)
  }
  const generate = useMutation({ mutationFn: () => api.createDomain(service.id, env, {}), onSuccess: show })
  const remove = useMutation({
    mutationFn: (a: Domain | TCPProxy) => ('hostname' in a ? api.deleteDomain(a.id) : api.deleteTCPProxy(a.id)),
    onSuccess: (_, a) => {
      setRemoving(undefined)
      withViewTransition(() => {
        qc.setQueryData<Domain[]>(keys.domains(service.id, env), (l) => l?.filter((x) => x.id !== a.id))
        qc.setQueryData<TCPProxy[]>(keys.tcpProxies(service.id, env), (l) => l?.filter((x) => x.id !== a.id))
      })
      refresh()
    },
  })

  // The canvas knows how many there are, so what stands below does not move when they arrive.
  if (domains.isPending || proxies.isPending) return <SkeletonRows rows={Math.min(ctx.node.domains?.length ?? 0, FIRST) + 1} mark />

  const names = domains.data ?? []
  const ports = proxies.data ?? []
  const quiet = names.filter((d) => ['live', 'local'].includes(d.dns.state) && d.id !== fresh && d.hostname !== led)
  const folded = new Set(all || quiet.length <= FIRST + 2 ? [] : quiet.slice(FIRST).map((d) => d.id))
  const running = ctx.node.deployment?.status === 'active'
  const menu = (
    <>
      <MenuItem icon={<Globe />} onSelect={() => setAdding('domain')}>
        Custom Domain…
      </MenuItem>
      {!names.some((d) => d.kind === 'generated') && (
        <MenuItem icon={<Sparkles />} onSelect={() => generate.mutate()}>
          Generated Domain
        </MenuItem>
      )}
      <MenuItem icon={<EthernetPort />} onSelect={() => setAdding('tcp')}>
        TCP Proxy…
      </MenuItem>
    </>
  )
  const failed = [
    { title: 'Domains', query: domains },
    { title: 'TCP proxies', query: proxies },
  ].filter((f) => f.query.isError)
  return (
    <>
      <Group>
        {names
          .filter((d) => !folded.has(d.id))
          .map((d) => (
            <Entry key={d.id} id={d.id} fresh={fresh === d.id}>
              <DomainRow d={d} fresh={fresh === d.id} onRemove={() => setRemoving(d)} />
            </Entry>
          ))}
        <ShowMore left={folded.size} onPress={() => setAll(true)} />
        {ports.map((p) => (
          <Entry key={p.id} id={p.id} fresh={fresh === p.id}>
            <Anchor id={portOf(p)}>
              <Row
                lead={
                  <span className="flex w-5 justify-center">
                    <Dot tone={running ? 'success' : 'neutral'} label={running ? 'Open' : 'Open, and nothing answers until the service runs'} />
                  </span>
                }
                title={<Host>{portOf(p)}</Host>}
                note={<span className="sm:hidden">TCP · port {p.applicationPort}</span>}
                value={<span className="max-sm:hidden">TCP · port {p.applicationPort}</span>}
                menuLabel={`${portOf(p)}: more`}
                menu={
                  <>
                    <MenuItem icon={<Copy />} onSelect={() => void copyText(portOf(p), 'Address')}>
                      Copy Address
                    </MenuItem>
                    {canEdit && (
                      <MenuItem icon={<Trash2 />} danger onSelect={() => setRemoving(p)}>
                        Remove…
                      </MenuItem>
                    )}
                  </>
                }
              />
            </Anchor>
          </Entry>
        ))}
        {failed.map((f) => (
          <Unread key={f.title} title={f.title} error={f.query.error} onRetry={f.query.refetch} />
        ))}
        {names.length + ports.length + failed.length === 0 ? (
          <EmptyRow
            action={
              canEdit && (
                <MenuRoot>
                  <MenuTrigger asChild>
                    <Button variant="primary" size="sm" loading={generate.isPending}>
                      Add Address
                    </Button>
                  </MenuTrigger>
                  <MenuContent align="end">{menu}</MenuContent>
                </MenuRoot>
              )
            }
          >
            Not reachable from the internet
          </EmptyRow>
        ) : (
          canEdit && failed.length < 2 && (
            <ActionMenu icon={<Plus />} menu={menu}>
              Add Address
            </ActionMenu>
          )
        )}
      </Group>
      <DialogRoot open={adding === 'domain'} onOpenChange={(o) => !o && setAdding(undefined)}>
        <DialogContent title="Add Custom Domain">
          <DomainForm onAdded={show} onDone={() => setAdding(undefined)} />
        </DialogContent>
      </DialogRoot>
      <DialogRoot open={adding === 'tcp'} onOpenChange={(o) => !o && setAdding(undefined)}>
        <DialogContent title="Add TCP Proxy" description="For what does not speak HTTP. It gets a port of its own on the internet, open to everyone.">
          <PortForm onAdded={(p) => added(p.id)} onDone={() => setAdding(undefined)} />
        </DialogContent>
      </DialogRoot>
      <RemoveDialog address={removing} loading={remove.isPending} onCancel={() => setRemoving(undefined)} onConfirm={(a) => remove.mutate(a)} />
    </>
  )
}

/** One address, that slides into its place and out of it. */
function Entry({ id, fresh, children }: { id: string; fresh: boolean; children: ReactNode }) {
  return (
    <div style={{ viewTransitionName: `address-${id}` }} className={cn(fresh && 'animate-row-fresh')}>
      {children}
    </div>
  )
}

function RemoveDialog({ address, loading, onCancel, onConfirm }: { address: Domain | TCPProxy | undefined; loading: boolean; onCancel: () => void; onConfirm: (a: Domain | TCPProxy) => void }) {
  // Kept while the dialog closes.
  const [last, setLast] = useState(address)
  if (address && address !== last) setLast(address)
  const domain = last && 'hostname' in last
  return (
    <ConfirmDialog
      open={!!address}
      onOpenChange={(o) => !o && onCancel()}
      title={`Remove ${!last ? '' : domain ? last.hostname : portOf(last)}?`}
      description={domain ? 'It stops leading to the service at once.' : 'Whoever is connected through it loses the connection. Another one gets another port.'}
      confirmLabel="Remove"
      danger
      loading={loading}
      onConfirm={() => last && onConfirm(last)}
    />
  )
}

const checkPort = wholeNumber(1, 65535)

function DomainForm({ onAdded, onDone }: { onAdded: (d: Domain) => void; onDone: () => void }) {
  const { ctx } = useSettings()
  const [text, setText] = useState('')
  const [left, setLeft] = useState(false)
  const [port, setPort] = useState('')
  const hostname = asDomain(text)
  const wrong = checkDomain(hostname)
  return (
    <DialogForm
      submit="Add"
      disabled={!hostname || !!wrong || !!checkPort(port)}
      onDone={onDone}
      onSubmit={async () => onAdded(await api.createDomain(ctx.node.service.id, ctx.environment.id, { hostname, targetPort: port ? Number(port) : undefined }))}
    >
      <Field label="Domain" htmlFor="domain-name" error={left ? wrong : undefined}>
        <Input
          id="domain-name"
          placeholder="app.example.com"
          spellCheck={false}
          autoComplete="off"
          autoCapitalize="none"
          inputMode="url"
          value={text}
          aria-invalid={(left && !!wrong) || undefined}
          onChange={(e) => {
            setText(e.target.value)
            setLeft(false)
          }}
          onBlur={() => setLeft(true)}
        />
      </Field>
      <NumberField label="Port" value={port} onChange={setPort} check={checkPort} placeholder="The one the service listens on" />
    </DialogForm>
  )
}

function PortForm({ onAdded, onDone }: { onAdded: (p: TCPProxy) => void; onDone: () => void }) {
  const { ctx } = useSettings()
  const [port, setPort] = useState('')
  return (
    <DialogForm submit="Add" disabled={!port || !!checkPort(port)} onDone={onDone} onSubmit={async () => onAdded(await api.createTCPProxy(ctx.node.service.id, ctx.environment.id, Number(port)))}>
      <NumberField label="Port of the service" value={port} onChange={setPort} check={checkPort} placeholder="5432" />
    </DialogForm>
  )
}
