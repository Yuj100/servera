import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ChevronRight, Cloud, HardDrive, ShieldCheck, TriangleAlert } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { DoneButton } from '@/components/ui/DoneButton'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input, Switch, Textarea } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage, isApiError } from '@/lib/api'
import { cn } from '@/lib/cn'
import { useFlash } from '@/lib/motion'
import { keys, useBackupTarget } from '@/lib/queries'
import { REDACTED, type BackupTarget, type SFTPHostKey } from '@/lib/types'
import { PROVIDERS, STORAGE_BOX_PORT, describeTarget, guessProvider, providerByID, s3Endpoint, storageBoxUser, type ProviderID } from './providers'
import { SettingRow } from '@/components/OldPane'

/** Where off-site copies go: one row when there is a destination, a button when there is none. */
export function Destination() {
  const target = useBackupTarget()
  const qc = useQueryClient()
  const [editing, setEditing] = useState(false)
  const [removing, setRemoving] = useState(false)
  const [tested, flashTested] = useFlash(2400)
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: keys.backupTarget })
    void qc.invalidateQueries({ queryKey: keys.backupOverview })
  }
  // Saving the stored target again runs the same write, read-back and delete test.
  const test = useMutation({
    mutationFn: api.putBackupTarget,
    onSuccess: flashTested,
  })
  const remove = useMutation({
    mutationFn: api.deleteBackupTarget,
    onSuccess: () => {
      setRemoving(false)
      refresh()
    },
  })

  if (target.isPending) return <SkeletonRows rows={1} />
  if (target.isError) {
    const msg = isApiError(target.error) && target.error.status === 403 ? 'Only the installation’s admin manages backups.' : errorMessage(target.error)
    return <ErrorState message={msg} onRetry={() => void target.refetch()} />
  }
  const current = target.data.target ?? null
  const provider = current ? providerByID(guessProvider(current).id) : null

  return (
    <>
      <SettingRow
        lead={
          current?.type === 'sftp' ? <HardDrive className="size-5 shrink-0 text-fg-muted" /> : <Cloud className="size-5 shrink-0 text-fg-muted" />
        }
        title={current && provider ? provider.name : 'Destination'}
        description={
          current ? (
            <span className="font-mono text-caption">{describeTarget(current)}</span>
          ) : (
            'None yet: backups stay on this server only. S3-compatible storage or an SFTP server takes encrypted copies.'
          )
        }
      >
        {current ? (
          <>
            <DoneButton variant="ghost" loading={test.isPending} done={tested} doneLabel="Works" onClick={() => test.mutate(current)}>
              Test
            </DoneButton>
            <Button variant="ghost" className="text-fg-muted" onClick={() => setRemoving(true)}>
              Remove
            </Button>
            <Button onClick={() => setEditing(true)}>Change</Button>
          </>
        ) : (
          <Button variant="primary" onClick={() => setEditing(true)}>
            Add Destination
          </Button>
        )}
      </SettingRow>
      <DestinationDialog key={JSON.stringify(current)} open={editing} onOpenChange={setEditing} current={current} onSaved={refresh} />
      <ConfirmDialog
        open={removing}
        onOpenChange={setRemoving}
        title="Remove the off-site destination?"
        description="New backups stay on this server only. Copies already uploaded are kept at the destination."
        confirmLabel="Remove Destination"
        loading={remove.isPending}
        onConfirm={() => remove.mutate()}
      />
    </>
  )
}

type Step = 'pick' | 'details' | 'trust'

interface Draft {
  provider: ProviderID
  /** The region, Cloudflare account ID, or (for other S3) the endpoint itself. */
  where: string
  host: string
  port: number
  user: string
  auth: 'password' | 'key'
  password: string
  privateKey: string
  hostKey: string
  /** The host and port hostKey was read from: a change asks again. */
  keyFor: string
  bucket: string
  region: string
  accessKey: string
  secretKey: string
  pathStyle: boolean
  prefix: string
  insecure: boolean
}

function draftOf(current: BackupTarget | null): Draft {
  const guess = current ? guessProvider(current) : { id: 'hetzner' as ProviderID, value: '' }
  const s = current?.sftp
  const s3 = current?.s3
  return {
    provider: guess.id,
    where: guess.value,
    host: s?.host ?? '',
    port: s?.port ?? STORAGE_BOX_PORT,
    user: s?.user ?? '',
    auth: s?.privateKey ? 'key' : 'password',
    password: s?.password ?? '',
    privateKey: s?.privateKey ?? '',
    hostKey: s?.hostKey ?? '',
    keyFor: s ? `${s.host}:${s.port}` : '',
    bucket: s3?.bucket ?? '',
    region: s3?.region ?? '',
    accessKey: s3?.accessKey ?? '',
    secretKey: s3?.secretKey ?? '',
    pathStyle: !!s3?.pathStyle,
    prefix: current?.prefix ?? 'servera',
    insecure: !!(s?.insecureIgnoreHostKey || s3?.insecure),
  }
}

/** The dialog that adds or changes the destination: the provider first, then only what it needs. */
function DestinationDialog({
  open,
  onOpenChange,
  current,
  onSaved,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  current: BackupTarget | null
  onSaved: () => void
}) {
  const [step, setStep] = useState<Step>(current ? 'details' : 'pick')
  const [d, setD] = useState<Draft>(() => draftOf(current))
  const [more, setMore] = useState(d.insecure)
  const [offered, setOffered] = useState<SFTPHostKey | null>(null)
  const set = (p: Partial<Draft>) => setD((v) => ({ ...v, ...p }))
  const provider = providerByID(d.provider)
  const sftp = provider.kind === 'sftp'
  const port = d.provider === 'hetzner' ? STORAGE_BOX_PORT : Number(d.port) || 22
  const reset = (o: boolean) => {
    if (!o) {
      setStep(current ? 'details' : 'pick')
      setD(draftOf(current))
      setOffered(null)
      save.reset()
      readKey.reset()
    }
    onOpenChange(o)
  }

  const body = (hostKey = d.hostKey): Parameters<typeof api.putBackupTarget>[0] => {
    const prefix = d.prefix.trim() || undefined
    if (sftp) {
      return {
        type: 'sftp',
        prefix,
        sftp: {
          host: d.host.trim(),
          port,
          user: d.user.trim(),
          password: d.auth === 'password' ? d.password || undefined : undefined,
          privateKey: d.auth === 'key' ? d.privateKey || undefined : undefined,
          hostKey: hostKey.trim() || undefined,
          insecureIgnoreHostKey: d.insecure || undefined,
        },
      }
    }
    return {
      type: 's3',
      prefix,
      s3: {
        endpoint: s3Endpoint(d.provider, d.where),
        region: d.provider === 'r2' ? 'auto' : d.provider === 's3' ? d.region.trim() || undefined : d.where.trim(),
        bucket: d.bucket.trim(),
        accessKey: d.accessKey.trim(),
        secretKey: d.secretKey,
        pathStyle: d.provider === 's3' ? d.pathStyle || undefined : undefined,
        insecure: d.insecure || undefined,
      },
    }
  }

  const save = useMutation({
    mutationFn: api.putBackupTarget,
    // The form shows a failure itself.
    meta: { silent: true },
    onSuccess: () => {
      toast.success('Destination saved: a test file was written, read back and deleted')
      onSaved()
      reset(false)
    },
  })
  // An SFTP server's key is read from the server and trusted once it is checked (as ssh asks).
  const readKey = useMutation({
    mutationFn: api.sftpHostKey,
    // The form shows a failure itself.
    meta: { silent: true },
    onSuccess: (k) => {
      setOffered(k)
      setStep('trust')
    },
  })
  const submit = () => {
    if (sftp && !d.insecure && (!d.hostKey || d.keyFor !== `${d.host.trim()}:${port}`)) {
      readKey.mutate({ host: d.host.trim(), port })
      return
    }
    save.mutate(body())
  }
  const stored = (v: string) => (v === REDACTED ? 'A value is stored; leave it to keep it.' : undefined)
  const error = save.error ?? readKey.error

  return (
    <DialogRoot open={open} onOpenChange={reset}>
      <DialogContent
        size="lg"
        title={step === 'pick' ? 'Where should backups go?' : step === 'trust' ? 'Trust this server?' : provider.name}
        description={
          step === 'pick'
            ? undefined
            : step === 'trust'
              ? 'Compare the fingerprint with the one your provider shows. Servera only connects to this server from now on.'
              : undefined
        }
      >
        {step === 'pick' && (
          <div className="grid grid-cols-2 gap-2">
            {PROVIDERS.map((p, i) => (
              <button
                key={p.id}
                type="button"
                autoFocus={i === 0}
                onClick={() => {
                  set({ provider: p.id, port: p.id === 'hetzner' ? STORAGE_BOX_PORT : d.port === STORAGE_BOX_PORT ? 22 : d.port })
                  setStep('details')
                }}
                className="flex items-center gap-3 rounded-card px-3.5 py-3 text-left shadow-[inset_0_0_0_1px_var(--border)] transition-colors hover:bg-surface-2/60"
              >
                {p.kind === 'sftp' ? <HardDrive className="size-5 shrink-0 text-fg-muted" /> : <Cloud className="size-5 shrink-0 text-fg-muted" />}
                <span className="min-w-0">
                  <span className="block text-body font-medium">{p.name}</span>
                  <span className="block truncate text-caption text-fg-muted">{p.note}</span>
                </span>
              </button>
            ))}
          </div>
        )}

        {step === 'details' && (
          <form
            id="destination-form"
            className="flex flex-col gap-4"
            onSubmit={(e) => {
              e.preventDefault()
              submit()
            }}
          >
            {sftp ? (
              <>
                <div className={cn('grid gap-3', d.provider === 'hetzner' ? 'grid-cols-1' : 'grid-cols-[1fr_96px]')}>
                  <Field label="Host" htmlFor="dest-host">
                    <Input
                      id="dest-host"
                      required
                      autoFocus
                      spellCheck={false}
                      placeholder={d.provider === 'hetzner' ? 'u123456.your-storagebox.de' : 'backup.example.com'}
                      value={d.host}
                      onChange={(e) => {
                        const host = e.target.value
                        // A Storage Box's user is its name: fill it in while it is empty or still the guess.
                        const guess = d.provider === 'hetzner' ? storageBoxUser(host) : undefined
                        set({ host, ...(guess && (!d.user || d.user === storageBoxUser(d.host)) ? { user: guess } : {}) })
                      }}
                    />
                  </Field>
                  {d.provider !== 'hetzner' && (
                    <Field label="Port" htmlFor="dest-port">
                      <Input id="dest-port" type="number" min={1} max={65535} value={d.port || ''} onChange={(e) => set({ port: Number(e.target.value) })} />
                    </Field>
                  )}
                </div>
                <Field label="User" htmlFor="dest-user">
                  <Input id="dest-user" required spellCheck={false} autoComplete="off" value={d.user} onChange={(e) => set({ user: e.target.value })} />
                </Field>
                {d.auth === 'password' ? (
                  <Field label="Password" htmlFor="dest-password" hint={stored(d.password)}>
                    <Input id="dest-password" type="password" autoComplete="new-password" value={d.password} onChange={(e) => set({ password: e.target.value })} />
                  </Field>
                ) : (
                  <Field label="Private key" htmlFor="dest-key" hint={stored(d.privateKey) ?? 'OpenSSH or PEM, without a passphrase.'}>
                    <Textarea id="dest-key" rows={4} spellCheck={false} className="font-mono text-caption" placeholder="-----BEGIN OPENSSH PRIVATE KEY-----" value={d.privateKey} onChange={(e) => set({ privateKey: e.target.value })} />
                  </Field>
                )}
                <button type="button" className="-mt-1 w-fit text-caption text-fg-muted hover:text-fg" onClick={() => set({ auth: d.auth === 'password' ? 'key' : 'password' })}>
                  {d.auth === 'password' ? 'Use a private key instead' : 'Use a password instead'}
                </button>
              </>
            ) : (
              <>
                {d.provider === 's3' ? (
                  <div className="grid grid-cols-2 gap-3">
                    <Field label="Endpoint" htmlFor="dest-endpoint" hint="host[:port], without https://">
                      <Input id="dest-endpoint" required autoFocus spellCheck={false} placeholder="s3.example.com" value={d.where} onChange={(e) => set({ where: e.target.value })} />
                    </Field>
                    <Field label="Region" htmlFor="dest-region" hint="Optional.">
                      <Input id="dest-region" spellCheck={false} value={d.region} onChange={(e) => set({ region: e.target.value })} />
                    </Field>
                  </div>
                ) : (
                  <Field
                    label={d.provider === 'r2' ? 'Account ID' : 'Region'}
                    htmlFor="dest-where"
                    hint={<span className="font-mono">{s3Endpoint(d.provider, d.where || (d.provider === 'r2' ? '<account-id>' : '<region>'))}</span>}
                  >
                    <Input
                      id="dest-where"
                      required
                      autoFocus
                      spellCheck={false}
                      placeholder={{ aws: 'eu-central-1', backblaze: 'eu-central-003', r2: '', wasabi: 'eu-central-1' }[d.provider as 'aws']}
                      value={d.where}
                      onChange={(e) => set({ where: e.target.value })}
                    />
                  </Field>
                )}
                <Field label="Bucket" htmlFor="dest-bucket">
                  <Input id="dest-bucket" required spellCheck={false} value={d.bucket} onChange={(e) => set({ bucket: e.target.value })} />
                </Field>
                <div className="grid grid-cols-2 gap-3">
                  <Field label="Access key" htmlFor="dest-access">
                    <Input id="dest-access" required spellCheck={false} autoComplete="off" value={d.accessKey} onChange={(e) => set({ accessKey: e.target.value })} />
                  </Field>
                  <Field label="Secret key" htmlFor="dest-secret" hint={stored(d.secretKey)}>
                    <Input id="dest-secret" required type="password" autoComplete="new-password" value={d.secretKey} onChange={(e) => set({ secretKey: e.target.value })} />
                  </Field>
                </div>
              </>
            )}

            <div>
              <button type="button" aria-expanded={more} onClick={() => setMore((m) => !m)} className="flex items-center gap-1 text-caption font-medium text-fg-muted hover:text-fg">
                <ChevronRight className={cn('size-3.5 transition-transform', more && 'rotate-90')} />
                More options
              </button>
              {more && (
                <div className="mt-3 flex flex-col gap-4 animate-expand">
                  <Field label={sftp ? 'Folder' : 'Key prefix'} htmlFor="dest-prefix">
                    <Input id="dest-prefix" spellCheck={false} placeholder="servera" value={d.prefix} onChange={(e) => set({ prefix: e.target.value })} />
                  </Field>
                  {d.provider === 's3' && (
                    <div className="flex items-center justify-between gap-3">
                      <span className="text-body">Path-style addressing</span>
                      <Switch label="Path-style addressing" checked={d.pathStyle} onChange={(v) => set({ pathStyle: v })} />
                    </div>
                  )}
                  <div className="flex items-center justify-between gap-3">
                    <span className="flex items-center gap-1.5 text-body text-danger">
                      <TriangleAlert className="size-3.5" />
                      {sftp ? 'Skip checking the server’s identity' : 'Use plain HTTP'}
                      <span className="text-caption text-fg-muted">(local tests only)</span>
                    </span>
                    <Switch label={sftp ? 'Skip host key check' : 'Use plain HTTP'} checked={d.insecure} onChange={(v) => set({ insecure: v })} />
                  </div>
                </div>
              )}
            </div>
            {error && <ErrorState message={errorMessage(error)} />}
          </form>
        )}

        {step === 'trust' && offered && (
          <div className="flex flex-col gap-3">
            <div className="flex items-center gap-3">
              <ShieldCheck className="size-5 shrink-0 text-fg-muted" />
              <div className="min-w-0">
                <p className="font-mono text-body break-all">{offered.fingerprint}</p>
                <p className="text-caption text-fg-muted">
                  {offered.type} · {d.host.trim()}:{port}
                </p>
              </div>
            </div>
            {save.error && <ErrorState message={errorMessage(save.error)} />}
          </div>
        )}

        {step !== 'pick' && (
          <DialogFooter>
            {step === 'trust' ? (
              <Button variant="ghost" onClick={() => setStep('details')}>
                Back
              </Button>
            ) : (
              !current && (
                <Button variant="ghost" onClick={() => setStep('pick')}>
                  Back
                </Button>
              )
            )}
            {step === 'trust' && offered ? (
              <Button
                variant="primary"
                loading={save.isPending}
                onClick={() => {
                  set({ hostKey: offered.hostKey, keyFor: `${d.host.trim()}:${port}` })
                  save.mutate(body(offered.hostKey))
                }}
              >
                {save.isPending ? 'Testing…' : 'Trust and Save'}
              </Button>
            ) : (
              <Button type="submit" form="destination-form" variant="primary" loading={save.isPending || readKey.isPending}>
                {save.isPending ? 'Testing…' : 'Test and Save'}
              </Button>
            )}
          </DialogFooter>
        )}
      </DialogContent>
    </DialogRoot>
  )
}
