import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronRight, CircleCheck, CircleDashed, Clock, Gauge, Globe, LockKeyhole, LockKeyholeOpen, RefreshCw, Trash2, TriangleAlert } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { CopyButton } from '@/components/ui/CopyButton'
import { CopyInline } from '@/components/ui/CopyField'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { IconButton } from '@/components/ui/IconButton'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { domainCopy, domainHref, domainState, openHost } from '@/lib/domainState'
import { absoluteDate, relativeTime } from '@/lib/format'
import { rateLimitLabel } from '@/lib/rateLimit'
import { useFlash } from '@/lib/motion'
import { cloudflareQuery, keys, useIsAdmin } from '@/lib/queries'
import { CloudflareDomain, ConnectCloudflareHint } from './CloudflareDomain'
import { RateLimitDialog } from './RateLimitDialog'
import type { Domain } from '@/lib/types'

const toneText = { success: 'text-success', warning: 'text-warning', danger: 'text-danger', neutral: 'text-fg-muted', info: 'text-fg-muted' }

function StateIcon({ d }: { d: Domain }) {
  const s = d.dns?.state
  if (s === 'live') return <CircleCheck className="size-4 shrink-0 text-success" />
  if (s === 'local') return <Globe className="size-4 shrink-0 text-fg-muted" />
  if (s === 'ready') return <Clock className="size-4 shrink-0 text-warning" />
  if (s === 'unchecked' || !s) return <CircleDashed className="size-4 shrink-0 animate-spin text-fg-subtle [animation-duration:2.4s]" />
  return <TriangleAlert className={cn('size-4 shrink-0', s === 'error' ? 'text-danger' : 'text-warning')} />
}

/**
 * One public domain: its state in words, and until it is live, what was found and the record
 * to create, with Check Again. A live custom domain shows when its certificate runs out.
 */
export function DomainRow({ d, serviceId, envId, onRemove }: { d: Domain; serviceId: string; envId: string; onRemove: () => void }) {
  const qc = useQueryClient()
  const state = domainState(d)
  const needsWork = d.kind === 'custom' && d.dns && !['live', 'local', 'unchecked'].includes(d.dns.state)
  const isOwner = useIsAdmin()
  const cloudflare = useQuery({ ...cloudflareQuery, enabled: isOwner && d.kind === 'custom', staleTime: 5 * 60_000 })
  const showCloudflare = isOwner && (!!d.cloudflare || (needsWork && !!d.cloudflareZone))
  const [open, setOpen] = useState(false)
  const [limiting, setLimiting] = useState(false)
  const [checked, flashChecked] = useFlash()
  const replace = (fresh: Domain) =>
    qc.setQueryData<Domain[]>(keys.domains(serviceId, envId), (list) => list?.map((x) => (x.id === fresh.id ? fresh : x)))
  const recheck = useMutation({
    mutationFn: () => api.recheckDomain(d.id),
    // Shown beside its button, where the last check's time was.
    meta: { silent: true },
    onSuccess: (fresh) => {
      replace(fresh)
      flashChecked()
    },
  })
  // Behind sign-in (ADR 0058): only people who can see the project get through.
  const protect = useMutation({
    mutationFn: (on: boolean) => api.setDomainProtected(d.id, on),
    onSuccess: (fresh) => {
      replace(fresh)
      toast.success(fresh.protected ? `${d.hostname} is open only to this project's team` : `${d.hostname} is open to everyone`)
    },
  })
  const href = domainHref(d)
  const meta = [d.kind === 'generated' ? 'Generated' : 'Custom', d.targetPort ? `port ${d.targetPort}` : ''].filter(Boolean).join(' · ')

  return (
    <li className="group">
      <div className="flex items-center gap-3 py-2.5 pr-2 pl-4">
        <StateIcon d={d} />
        <div className="min-w-0 flex-1">
          {d.hostname.startsWith('*.') ? (
            // A wildcard is no address to open: every name under it is (ADR 0061).
            <span className="block truncate text-lead">{d.hostname}</span>
          ) : (
            <a href={href} target="_blank" rel="noreferrer noopener" className="block truncate text-lead hover:underline">
              {openHost(d)}
            </a>
          )}
          <span className="text-caption text-fg-muted">
            {meta}
            {d.protected && (
              <span className="text-fg">
                {' · '}
                <LockKeyhole className="mb-0.5 inline size-3" aria-hidden /> Team only
              </span>
            )}
            {d.rateLimit && (
              <span className="text-fg">
                {' · '}
                <Gauge className="mb-0.5 inline size-3" aria-hidden /> {rateLimitLabel(d.rateLimit)}
              </span>
            )}
            {d.dns?.state !== 'local' && <span className={toneText[state.tone]}> · {state.label}</span>}
            {d.dns?.state === 'live' && d.dns.certExpiresAt && (
              <span className="text-fg-subtle"> · certificate until {absoluteDate(d.dns.certExpiresAt)}</span>
            )}
          </span>
        </div>
        {(needsWork || (isOwner && d.cloudflare)) && (
          <button
            type="button"
            onClick={() => setOpen((o) => !o)}
            aria-expanded={open}
            className="inline-flex h-7 items-center gap-1 rounded-control px-2.5 text-caption font-medium text-fg-muted hover:bg-surface-3 hover:text-fg"
          >
            {needsWork ? 'Set Up' : 'Cloudflare'}
            <ChevronRight className={cn('size-3.5 transition-transform duration-surface', open && 'rotate-90')} />
          </button>
        )}
        <span className="flex items-center opacity-60 transition-opacity group-focus-within:opacity-100 group-hover:opacity-100">
          <CopyButton value={domainCopy(d)} label={`Copy ${d.hostname}`} />
          <IconButton
            size="sm"
            label={d.protected ? 'Open to Everyone' : 'Only This Project’s Team'}
            disabled={protect.isPending}
            onClick={() => protect.mutate(!d.protected)}
          >
            {d.protected ? <LockKeyholeOpen className="size-3.5" /> : <LockKeyhole className="size-3.5" />}
          </IconButton>
          <IconButton size="sm" label="Rate Limit…" onClick={() => setLimiting(true)}>
            <Gauge className="size-3.5" />
          </IconButton>
          <IconButton size="sm" label={`Remove ${d.hostname}`} onClick={onRemove}>
            <Trash2 className="size-3.5" />
          </IconButton>
        </span>
      </div>

      <RateLimitDialog d={d} open={limiting} onOpenChange={setLimiting} onDomain={replace} />

      {open && !needsWork && showCloudflare && (
        <div className="mx-3 mb-3 animate-expand">
          <CloudflareDomain d={d} live={d.dns?.state === 'live'} onDomain={replace} />
        </div>
      )}

      {needsWork && open && (
        <div className="mx-3 mb-3 flex flex-col gap-3.5 rounded-card bg-surface p-4 shadow-[inset_0_0_0_1px_var(--border)] animate-expand">
          <p className="text-body leading-relaxed">{d.dns.detail}</p>
          {showCloudflare && <CloudflareDomain d={d} live={false} onDomain={replace} />}
          {isOwner && !showCloudflare && cloudflare.data && !cloudflare.data.connected && (
            <ConnectCloudflareHint onCloudflare={d.dns?.dnsHost === 'Cloudflare'} />
          )}
          {d.dns.found.length > 0 && (
            <p className="text-caption text-fg-muted">
              Now: <span className="font-mono text-fg">{d.dns.found.join(' · ')}</span>
            </p>
          )}
          {d.cloudflare && d.dns.state !== 'ready' && (
            <p className="text-caption text-fg-muted">
              The record is in Cloudflare; public DNS shows it within a few minutes, and Servera checks again on its own.
            </p>
          )}
          {!d.cloudflare && d.records && d.records.length > 0 && (
            <div>
              <p className="mb-2 text-caption font-medium">
                {d.dns.state === 'ready'
                  ? 'The record is in place:'
                  : showCloudflare && !d.cloudflare
                    ? 'Or set it yourself:'
                    : 'At your DNS provider, set:'}
              </p>
              <table className="w-full overflow-hidden rounded-control text-caption shadow-[inset_0_0_0_1px_var(--border)]">
                <thead className="bg-surface-2/60 text-left text-micro text-fg-subtle">
                  <tr className="[&>th]:px-3 [&>th]:py-1.5 [&>th]:font-medium">
                    <th className="w-20">Type</th>
                    <th className="w-40">Name</th>
                    <th>Value</th>
                  </tr>
                </thead>
                <tbody className="font-mono">
                  {d.records.map((r) => (
                    <tr key={r.type + r.name + r.value} className="border-t border-border [&>td]:px-3 [&>td]:py-1.5">
                      <td>{r.type}</td>
                      <td>{r.name}</td>
                      <td>
                        <span className="flex items-center justify-between gap-2">
                          <span className="truncate">{r.value}</span>
                          {!r.value.includes(' ') && <CopyInline value={r.value} label={`Copy ${r.value}`} />}
                        </span>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
              {d.dns.state === 'proxied' || d.dns.provider === 'Cloudflare' ? (
                <p className="mt-2 text-caption text-fg-muted">
                  In Cloudflare, set the record to <span className="font-medium text-fg">DNS only</span> (grey cloud) until the
                  domain is live; the proxy can be turned back on afterwards.
                </p>
              ) : (
                <p className="mt-2 text-caption text-fg-muted">Lower the record&apos;s TTL first if you may want to move back quickly.</p>
              )}
            </div>
          )}
          <div className="flex items-center justify-between gap-3 border-t border-border pt-3">
            <span className="text-caption text-fg-subtle">
              {recheck.error ? (
                <span className="text-danger">{errorMessage(recheck.error)}</span>
              ) : d.dns.checkedAt ? (
                `Checked ${relativeTime(d.dns.checkedAt)} · again every 10 minutes`
              ) : (
                'Not checked yet'
              )}
            </span>
            <button
              type="button"
              onClick={() => recheck.mutate()}
              disabled={recheck.isPending || checked}
              className="inline-flex h-8 items-center gap-1.5 rounded-control px-3 text-caption font-medium shadow-[inset_0_0_0_1px_var(--border-strong)] hover:bg-surface-2 disabled:opacity-70"
            >
              {checked ? <DrawnCheck /> : <RefreshCw className={cn('size-3.5', recheck.isPending && 'animate-spin')} />}
              {checked ? 'Checked' : recheck.isPending ? 'Checking…' : 'Check Again'}
            </button>
          </div>
        </div>
      )}
    </li>
  )
}
