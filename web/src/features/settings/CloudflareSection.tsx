import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ChevronRight, ExternalLink, Globe } from 'lucide-react'
import { useState } from 'react'
import { ServiceIcon } from '@/components/ServiceIcon'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DoneButton } from '@/components/ui/DoneButton'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { useFlash } from '@/lib/motion'
import { cloudflareQuery, keys } from '@/lib/queries'
import type { CloudflareZoneDomain, SourceConfig } from '@/lib/types'
import { Group, Section } from '@/components/OldPane'

const cloudflareKey = keys.cloudflare
// Every service's domain list (keys.domains): zones decide which show Set Up with Cloudflare.
const isDomainsQuery = (q: { queryKey: readonly unknown[] }) => q.queryKey[0] === 'service' && q.queryKey[3] === 'domains'

/**
 * The Cloudflare API token that lets Servera set up custom domains (ADR 0023). Connected, it lists
 * each zone the token can edit with the custom domains Servera serves in it, and where each is
 * used; not connected, how to make a token.
 */
export function CloudflareSection() {
  const qc = useQueryClient()
  const status = useQuery(cloudflareQuery)
  const [replacing, setReplacing] = useState(false)
  const [confirmDisconnect, setConfirmDisconnect] = useState(false)
  const disconnect = useMutation({
    mutationFn: api.disconnectCloudflare,
    onSuccess: () => {
      setConfirmDisconnect(false)
      void qc.invalidateQueries({ queryKey: cloudflareKey })
      void qc.invalidateQueries({ predicate: isDomainsQuery })
    },
  })

  if (status.isPending) return <SkeletonRows rows={3} />
  if (status.error) return <ErrorState message={errorMessage(status.error)} />
  const st = status.data
  const domains = st.domains ?? []

  return (
    <div className="flex flex-col gap-10">
      <div className="flex items-start gap-4">
        <div className="min-w-0 flex-1">
          <p className="flex items-center gap-2.5 text-title font-semibold tracking-[-0.01em]">
            <span aria-hidden className={cn('size-2.5 shrink-0 rounded-full', !st.connected ? 'bg-fg-subtle' : st.error ? 'bg-warning' : 'bg-success')} />
            {!st.connected ? 'Not connected' : st.error ? 'Cloudflare does not answer' : 'Connected to Cloudflare'}
          </p>
          <p className="mt-1.5 pl-5 text-body text-fg-muted">
            {!st.connected
              ? 'Connect a token and custom domains on Cloudflare are set up from Servera, in one step you confirm.'
              : st.error
                ? st.error
                : `${st.zones.length} ${st.zones.length === 1 ? 'domain' : 'domains'} on Cloudflare, with ${domains.length === 0 ? 'none' : domains.length} of your custom domains in ${st.zones.length === 1 ? 'it' : 'them'}.`}
          </p>
        </div>
        {st.connected && !replacing && (
          <div className="flex shrink-0 gap-1">
            <Button size="sm" onClick={() => setReplacing(true)}>
              Replace Token
            </Button>
            <Button size="sm" variant="ghost" className="text-fg-muted" onClick={() => setConfirmDisconnect(true)}>
              Disconnect
            </Button>
          </div>
        )}
      </div>

      {(!st.connected || replacing) && <TokenForm replacing={replacing} onDone={() => setReplacing(false)} />}

      {st.connected && !st.error && st.zones.length > 0 && <Zones zones={st.zones} domains={domains} />}

      <ConfirmDialog
        open={confirmDisconnect}
        onOpenChange={setConfirmDisconnect}
        title="Disconnect Cloudflare?"
        description="Servera forgets the token. Records it already set up stay in Cloudflare and keep working; Move Back needs the token, so connect again before moving a domain back. Delete the token in Cloudflare too if you no longer need it."
        confirmLabel="Disconnect"
        loading={disconnect.isPending}
        onConfirm={() => disconnect.mutate()}
      />
    </div>
  )
}


/**
 * The zones the token can edit: those with custom domains here first, each a row that opens onto
 * its domains; then the rest, in a compact grid, as places a custom domain could go.
 */
function Zones({ zones, domains }: { zones: string[]; domains: CloudflareZoneDomain[] }) {
  const used = zones.filter((z) => domains.some((d) => d.zone === z))
  const unused = zones.filter((z) => !used.includes(z))
  // One zone in use opens by itself; with more, each opens on a click.
  const [open, setOpen] = useState<string[]>(used.length === 1 ? used : [])
  const toggle = (z: string) => setOpen((o) => (o.includes(z) ? o.filter((x) => x !== z) : [...o, z]))
  return (
    <>
      {used.length > 0 && (
        <Section
          title="In use"
          count={used.length}
          info="Domains on Cloudflare with custom domains of your services. Open one to see them; a domain's row opens its service. Set up by Servera: Servera made its DNS records and can put the old ones back from the service's settings."
        >
          <Group>
            {used.map((z) => (
              <Zone key={z} zone={z} domains={domains.filter((d) => d.zone === z)} open={open.includes(z)} onToggle={() => toggle(z)} />
            ))}
          </Group>
        </Section>
      )}
      {unused.length > 0 && (
        <Section
          title="Not used yet"
          count={unused.length}
          info="Domains the token can edit that no service here uses. Add a custom domain under one of them to a service, and Servera offers to set up its DNS."
        >
          <Group>
            <ul className="grid grid-cols-3 gap-x-4 px-4 py-3">
              {unused.map((z) => (
                <li key={z} className="flex min-w-0 items-center gap-2 py-1.5 text-body text-fg-muted">
                  <Globe className="size-3.5 shrink-0 text-fg-subtle" />
                  <span className="truncate">{z}</span>
                </li>
              ))}
            </ul>
          </Group>
        </Section>
      )}
    </>
  )
}

const isLive = (d: CloudflareZoneDomain) => d.dnsState === 'live' || d.dnsState === 'ready' || d.dnsState === 'proxied'

/** One zone in use: a row with how many domains and how they stand, opening onto the domains. */
function Zone({ zone, domains, open, onToggle }: { zone: string; domains: CloudflareZoneDomain[]; open: boolean; onToggle: () => void }) {
  // Waiting for DNS after Servera set it up is on its way; one pointing elsewhere needs someone.
  const pending = domains.filter((d) => !isLive(d))
  const blocked = pending.filter((d) => !d.setUpByServera).length
  return (
    <div>
      <button
        type="button"
        onClick={onToggle}
        aria-expanded={open}
        className="flex w-full items-center gap-3 px-4 py-3 text-left transition-colors hover:bg-surface-2/60"
      >
        <ChevronRight className={cn('size-4 shrink-0 text-fg-subtle transition-transform duration-surface', open && 'rotate-90')} />
        <Globe className="size-4 shrink-0 text-fg-muted" />
        <span className="min-w-0 flex-1 truncate">
          <span className="text-body font-medium">{zone}</span>
          <span className="ml-2 text-caption text-fg-subtle">{domains.length === 1 ? '1 domain' : `${domains.length} domains`}</span>
        </span>
        <span className="flex shrink-0 items-center gap-2 text-caption text-fg-muted">
          {pending.length === 0
            ? domains.length === 1
              ? 'Live'
              : 'All live'
            : blocked > 0
              ? `${blocked} not pointed here`
              : `${pending.length} waiting for DNS`}
          <span aria-hidden className={cn('size-2 rounded-full', pending.length === 0 ? 'bg-success' : blocked > 0 ? 'bg-warning' : 'bg-change')} />
        </span>
      </button>
      {open && (
        // A tree under the zone's globe: a trunk down to the last domain, a branch to each.
        <ul className="flex flex-col bg-bg/40 pb-1 animate-fade-in">
          {domains.map((d) => (
            <li
              key={`${d.hostname}-${d.environmentId}`}
              className="relative before:absolute before:top-0 before:left-[51px] before:h-full before:w-px before:bg-border-strong last:before:h-1/2 after:absolute after:top-1/2 after:left-[51px] after:h-px after:w-3 after:bg-border-strong"
            >
              <Link
                to="/projects/$projectId"
                params={{ projectId: d.projectId }}
                search={{ env: d.environmentId, service: d.serviceId, tab: 'settings' }}
                className="group flex items-center gap-3 py-2 pr-4 pl-[72px] transition-colors hover:bg-surface-2/60"
              >
                <span className="min-w-0 flex-1 truncate font-mono text-body">{d.hostname}</span>
                <span className="flex w-72 min-w-0 shrink-0 items-center gap-2 text-caption text-fg-muted">
                  <ServiceIcon
                    service={{ kind: d.serviceKind as never, template: d.serviceTemplate, icon: d.serviceIcon }}
                    source={{ type: d.sourceType, repo: d.repo } as SourceConfig}
                    size="xs"
                  />
                  <span className="truncate">
                    {d.projectName} / {d.serviceName}
                    {d.environmentName !== 'production' && <span className="text-fg-subtle"> · {d.environmentName}</span>}
                  </span>
                </span>
                <DomainState d={d} />
                <ChevronRight className="size-4 shrink-0 text-fg-subtle opacity-0 transition-opacity group-hover:opacity-100" />
              </Link>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

/** Where the domain stands, in words: what was found the last time its DNS was checked. */
function DomainState({ d }: { d: CloudflareZoneDomain }) {
  const live = d.dnsState === 'live' || d.dnsState === 'ready' || d.dnsState === 'proxied'
  const [label, tone] = live
    ? [d.setUpByServera ? 'Live, set up by Servera' : 'Live', 'bg-success']
    : d.setUpByServera
      ? ['Set up by Servera, waiting for DNS', 'bg-change animate-pulse-dot']
      : d.dnsState === 'elsewhere'
        ? ['Points elsewhere', 'bg-warning']
        : d.dnsState === 'missing'
          ? ['No DNS record yet', 'bg-warning']
          : d.dnsState === 'error'
            ? ['Could not be checked', 'bg-danger']
            : ['Not checked yet', 'bg-fg-subtle']
  return (
    <span className="flex w-56 shrink-0 items-center justify-end gap-2 text-caption text-fg-muted">
      {label}
      <span aria-hidden className={cn('size-2 rounded-full', tone)} />
    </span>
  )
}

/** Connecting (or replacing) the token: the four steps to make one, then the field. */
function TokenForm({ replacing, onDone }: { replacing: boolean; onDone: () => void }) {
  const qc = useQueryClient()
  const [token, setToken] = useState('')
  const [saved, flashSaved] = useFlash()
  const save = useMutation({
    mutationFn: () => api.saveCloudflare(token),
    // The form shows a failure itself.
    meta: { silent: true },
    onSuccess: (st) => {
      qc.setQueryData(cloudflareKey, st)
      void qc.invalidateQueries({ predicate: isDomainsQuery })
      setToken('')
      flashSaved()
      onDone()
    },
  })
  return (
    <Section
      title={replacing ? 'Replace the token' : 'Connect'}
      info="Servera stores the token encrypted and never shows it again. It needs only these two permissions, on the domains you serve from Servera."
    >
      <ol className="flex list-decimal flex-col gap-1.5 pl-5 text-body text-fg-muted marker:text-fg-subtle">
        <li>
          In Cloudflare, open{' '}
          <a href="https://dash.cloudflare.com/profile/api-tokens" target="_blank" rel="noreferrer noopener" className="inline-flex items-center gap-0.5 text-fg underline underline-offset-2">
            API Tokens
            <ExternalLink className="size-3" />
          </a>{' '}
          → <span className="text-fg">Create Custom Token</span>.
        </li>
        <li>
          Permissions: <span className="text-fg">Zone → Zone → Read</span> and <span className="text-fg">Zone → DNS → Edit</span>.
        </li>
        <li>Zone Resources: the domains you serve from Servera.</li>
      </ol>
      <form
        className="mt-2 flex items-end gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate()
        }}
      >
        <Field label="API token" htmlFor="cf-token" className="flex-1">
          <Input id="cf-token" type="password" autoComplete="off" spellCheck={false} value={token} onChange={(e) => setToken(e.target.value)} className="font-mono" />
        </Field>
        {replacing && (
          <Button
            type="button"
            variant="ghost"
            onClick={() => {
              setToken('')
              save.reset()
              onDone()
            }}
          >
            Cancel
          </Button>
        )}
        <DoneButton type="submit" variant="primary" done={saved} doneLabel="Connected" loading={save.isPending} disabled={!token.trim()}>
          {replacing ? 'Replace' : 'Connect'}
        </DoneButton>
      </form>
      {save.error && (
        <p className="text-caption text-danger" role="alert">
          {errorMessage(save.error)}
        </p>
      )}
    </Section>
  )
}
