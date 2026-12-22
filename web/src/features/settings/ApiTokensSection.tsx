import { useMutation, useQueryClient } from '@tanstack/react-query'
import { KeyRound, SquareTerminal, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { Choice } from '@/components/ui/Choice'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CopyField } from '@/components/ui/CopyField'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { Field, Input, Select } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { absoluteTime, relativeTime } from '@/lib/format'
import { keys, useCreateToken, useProjects, useRevokeToken, useTokens } from '@/lib/queries'
import type { APIToken } from '@/lib/types'
import { Dot, MoreRow, Section, type Tone, listClass } from '@/components/OldPane'
import { ProjectAccess } from './ProjectAccess'

const ACCESS = [
  { role: '', label: 'Same as yours', hint: 'Whatever your role allows in each project' },
  { role: 'admin', label: 'Full', hint: 'Deploys, changes settings, invites; never more than your role' },
  { role: 'member', label: 'Deploy', hint: 'Deploys, and changes services, variables and domains' },
  { role: 'viewer', label: 'Read only', hint: 'Sees projects, logs and metrics; changes nothing' },
] as const
const accessLabel = (role: string | null) => ACCESS.find((a) => a.role === (role ?? ''))?.label ?? role ?? ''

// `servera login` makes an unrestricted token per sign-in, named "CLI on <host>": they are sign-ins,
// not tokens someone made on purpose, so they are listed by machine.
const loginHost = (t: APIToken) => (/^CLI on /.test(t.name) && !t.role && !t.projects ? t.name.slice(7) : null)

/** The signed-in user's API tokens: the ones made on purpose, then the CLI sign-ins by machine. */
export function ApiTokensSection() {
  const tokens = useTokens()
  const projects = useProjects()
  const [creating, setCreating] = useState(false)
  const [toRevoke, setToRevoke] = useState<APIToken | null>(null)
  const [hostToRevoke, setHostToRevoke] = useState<{ host: string; ids: string[] } | null>(null)
  // When the list was read: how near each expiry is, measured once rather than on every render.
  const [now] = useState(() => Date.now())
  const [showExpired, setShowExpired] = useState(false)
  const revoke = useRevokeToken()
  const qc = useQueryClient()
  const revokeHost = useMutation({
    mutationFn: async (ids: string[]) => {
      for (const id of ids) await api.deleteToken(id)
    },
    onSuccess: (_r, ids) => {
      setHostToRevoke(null)
      toast.success(`${ids.length} ${ids.length === 1 ? 'sign-in' : 'sign-ins'} revoked`)
      void qc.invalidateQueries({ queryKey: keys.tokens })
    },
    // Those revoked before the failure are gone from the list.
    onError: () => void qc.invalidateQueries({ queryKey: keys.tokens }),
  })
  const projectName = (id: string) => projects.data?.find((p) => p.id === id)?.name ?? 'a deleted project'

  if (tokens.isPending) return <SkeletonRows rows={3} />
  if (tokens.isError) return <ErrorState message={errorMessage(tokens.error)} onRetry={() => void tokens.refetch()} />
  // Live tokens first, the busiest at the top; expired ones last, where they wait to be revoked.
  const expired = (t: APIToken) => !!t.expiresAt && new Date(t.expiresAt).getTime() <= now
  const made = tokens.data
    .filter((t) => !loginHost(t))
    .sort((a, b) => Number(expired(a)) - Number(expired(b)) || (b.lastUsedAt ?? '').localeCompare(a.lastUsedAt ?? ''))
  const live = made.filter((t) => !expired(t))
  const hosts = new Map<string, APIToken[]>()
  for (const t of tokens.data) {
    const h = loginHost(t)
    if (h) hosts.set(h, [...(hosts.get(h) ?? []), t])
  }
  const lastUse = (ts: APIToken[]) =>
    ts
      .map((t) => t.lastUsedAt)
      .filter((d): d is string => !!d)
      .sort()
      .at(-1)

  return (
    <div className="flex flex-col gap-10">
      <Section
        title="Tokens"
        count={made.length}
        info={
          <>
            For CI, scripts and AI agents, as <code className="font-mono">SERVERA_TOKEN</code>. A token acts as you: give it only the projects
            and the access it needs, and a date to expire.
          </>
        }
        action={
          <Button size="sm" variant="primary" onClick={() => setCreating(true)}>
            Create Token
          </Button>
        }
      >
        {made.length === 0 ? (
          <p className="text-body text-fg-muted">No tokens yet.</p>
        ) : (
          <div>
            <div className="-mx-3 flex items-center gap-4 px-3 pb-1 text-caption text-fg-subtle">
              <span className="flex-1 pl-8">Name and reach</span>
              <span className="hidden w-28 sm:block">Access</span>
              <span className="text-right sm:w-40">Last used</span>
              <span className="w-8" />
            </div>
            <ul className={listClass}>
              {(showExpired ? made : live).map((t) => (
                <TokenRow key={t.id} t={t} now={now} projectName={projectName} onRevoke={() => setToRevoke(t)} />
              ))}
              {made.length > live.length && (
                <MoreRow hidden={made.length - live.length} label="expired" open={showExpired} onToggle={() => setShowExpired((v) => !v)} />
              )}
            </ul>
          </div>
        )}
      </Section>

      {hosts.size > 0 && (
        <Section
          title="Command-line sign-ins"
          count={hosts.size}
          info={
            <>
              Each <code className="font-mono">servera login</code> signs a machine in with a token of its own, with your access to every project.
              Revoke a machine's when you no longer use the CLI there.
            </>
          }
        >
          <ul className={listClass}>
            {[...hosts.entries()].map(([host, ts]) => {
              const last = lastUse(ts)
              return (
                <li key={host} className="group flex items-center gap-4 px-3 py-3 transition-colors hover:bg-surface-2/60">
                  <SquareTerminal className="size-4 shrink-0 text-fg-subtle" aria-hidden />
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-body font-medium">{host}</span>
                    <span className="block truncate text-caption text-fg-muted">
                      {ts.length} {ts.length === 1 ? 'sign-in' : 'sign-ins'} · first {relativeTime(ts.map((t) => t.createdAt).sort()[0])}
                    </span>
                  </span>
                  <span className="text-right text-caption text-fg-muted sm:w-40">{last ? `Used ${relativeTime(last)}` : 'Never used'}</span>
                  <Button size="sm" variant="ghost" onClick={() => setHostToRevoke({ host, ids: ts.map((t) => t.id) })}>
                    Revoke All
                  </Button>
                </li>
              )
            })}
          </ul>
        </Section>
      )}

      <CreateTokenDialog open={creating} onOpenChange={setCreating} />
      <ConfirmDialog
        open={toRevoke !== null}
        onOpenChange={(o) => !o && setToRevoke(null)}
        title={`Revoke ${toRevoke?.name}?`}
        description="Anything using it (CI, a script, an AI agent) stops working at once."
        confirmLabel="Revoke Token"
        danger
        loading={revoke.isPending}
        onConfirm={() => toRevoke && revoke.mutate(toRevoke.id, { onSuccess: () => setToRevoke(null) })}
      />
      <ConfirmDialog
        open={hostToRevoke !== null}
        onOpenChange={(o) => !o && setHostToRevoke(null)}
        title={`Sign the CLI out on ${hostToRevoke?.host}?`}
        description={`Its ${hostToRevoke?.ids.length} ${hostToRevoke?.ids.length === 1 ? 'token stops' : 'tokens stop'} working; servera login signs it in again.`}
        confirmLabel="Revoke All"
        danger
        loading={revokeHost.isPending}
        onConfirm={() => hostToRevoke && revokeHost.mutate(hostToRevoke.ids)}
      />
    </div>
  )
}

function TokenRow({ t, now, projectName, onRevoke }: { t: APIToken; now: number; projectName: (id: string) => string; onRevoke: () => void }) {
  const left = t.expiresAt ? new Date(t.expiresAt).getTime() - now : null
  const [state, tone]: [string, Tone] =
    left != null && left <= 0
      ? ['Expired', 'danger']
      : left != null && left < 7 * 86400_000
        ? [`Expires ${relativeTime(t.expiresAt!)}`, 'warning']
        : [t.lastUsedAt ? `Used ${relativeTime(t.lastUsedAt)}` : 'Never used', t.lastUsedAt ? 'success' : 'neutral']
  return (
    <li
      style={{ viewTransitionName: `token-${t.id}` }}
      className={cn('group flex items-center gap-4 px-3 py-3 transition-colors hover:bg-surface-2/60', left != null && left <= 0 && 'opacity-55')}
    >
      <KeyRound className="size-4 shrink-0 text-fg-subtle" aria-hidden />
      <span className="min-w-0 flex-1">
        <span className="block truncate text-body font-medium">{t.name}</span>
        <span className="block truncate text-caption text-fg-muted">
          <code className="font-mono">{t.prefix}…</code>
          <span className="sm:hidden"> · {accessLabel(t.role)}</span> · {t.projects ? t.projects.map(projectName).join(', ') : 'every project'}
          {t.expiresAt && left != null && left > 7 * 86400_000 && <span title={absoluteTime(t.expiresAt)}> · expires {relativeTime(t.expiresAt)}</span>}
        </span>
      </span>
      <span className="hidden w-28 shrink-0 text-caption text-fg-muted sm:block">{accessLabel(t.role)}</span>
      <span className="flex max-w-32 shrink-0 items-center justify-end gap-2 text-caption text-fg-muted sm:w-40 sm:max-w-none">
        <span className="truncate">{state}</span>
        <Dot tone={tone} />
      </span>
      <span className="flex w-8 shrink-0 justify-end">
        <IconButton size="sm" label={`Revoke ${t.name}`} onClick={onRevoke} className="opacity-0 transition-opacity group-hover:opacity-100 focus-visible:opacity-100">
          <Trash2 className="size-3.5" />
        </IconButton>
      </span>
    </li>
  )
}

/** Making a token: its name, access, expiry and projects; then the token, shown once. */
function CreateTokenDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const projects = useProjects()
  const [name, setName] = useState('')
  const [role, setRole] = useState<(typeof ACCESS)[number]['role']>('')
  const [scope, setScope] = useState<string[]>([])
  const [onlySome, setOnlySome] = useState(false)
  const [days, setDays] = useState('90')
  // The dialog shows a failure itself.
  const create = useCreateToken({ silent: true })
  const close = () => {
    onOpenChange(false)
    // Forget the token once the dialog has gone, so it is not shown again.
    setTimeout(() => {
      setName('')
      setRole('')
      setScope([])
      setOnlySome(false)
      setDays('90')
      create.reset()
    }, 200)
  }
  const token = create.data?.token
  return (
    <DialogRoot open={open} onOpenChange={(o) => (o ? onOpenChange(true) : close())}>
      <DialogContent
        size="lg"
        title={token ? 'Token created' : 'Create a token'}
        description={token ? 'Shown only now. Copy it into your CI secrets or the agent’s settings.' : undefined}
      >
        {token ? (
          <>
            <CopyField value={token} label="Copy token" />
            <DialogFooter>
              <Button variant="primary" onClick={close}>
                Done
              </Button>
            </DialogFooter>
          </>
        ) : (
          <form
            className="flex flex-col gap-5"
            onSubmit={(e) => {
              e.preventDefault()
              create.mutate({ name: name.trim(), role, projects: onlySome ? scope : [], expiresInDays: Number(days) || 0 })
            }}
          >
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-[1fr_160px]">
              <Field label="Name" htmlFor="tok-name">
                <Input id="tok-name" autoFocus required placeholder="GitHub Actions" value={name} onChange={(e) => setName(e.target.value)} />
              </Field>
              <Field label="Expires" htmlFor="tok-exp">
                <Select id="tok-exp" value={days} onChange={(e) => setDays(e.target.value)}>
                  <option value="30">In 30 days</option>
                  <option value="90">In 90 days</option>
                  <option value="365">In a year</option>
                  <option value="0">Never</option>
                </Select>
              </Field>
            </div>
            <div className="flex flex-col gap-2">
              <span className="text-body font-medium">Access</span>
              <div role="radiogroup" aria-label="Access" className="grid grid-cols-2 gap-2">
                {ACCESS.map((a) => (
                  <Choice key={a.role} on={role === a.role} onSelect={() => setRole(a.role)} title={a.label} text={a.hint} />
                ))}
              </div>
            </div>
            <ProjectAccess projects={projects.data ?? []} value={scope} onChange={setScope} only={onlySome} onOnlyChange={setOnlySome} />
            {create.error && <ErrorState message={errorMessage(create.error)} />}
            <DialogFooter>
              <Button variant="ghost" onClick={close}>
                Cancel
              </Button>
              <Button type="submit" variant="primary" loading={create.isPending} disabled={!name.trim() || (onlySome && scope.length === 0)}>
                Create Token
              </Button>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </DialogRoot>
  )
}
