import { useMutation } from '@tanstack/react-query'
import { ChevronRight } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { DialogStep } from '@/components/ui/DialogStep'
import { DoneButton } from '@/components/ui/DoneButton'
import { ErrorDetails } from '@/components/ui/ErrorDetails'
import { Form } from '@/components/ui/Form'
import { Field, Input, Select, Switch, Textarea } from '@/components/ui/Input'
import { Pick, PickList } from '@/components/ui/PickList'
import { ProblemNote } from '@/components/ui/ProblemNote'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { useFlash } from '@/lib/motion'
import type { BackupTarget, SFTPHostKey } from '@/lib/types'
import { addressOf, draftOf, endpointOf, hasSecret, isUnusual, movesFrom, needsTrust, targetOf, withProvider, type Draft } from './draft'
import { answerOf, speaksPlain, storageProblem } from './problems'
import { ProviderMark } from './ProviderMark'
import { PROVIDERS, providerByID, s3Endpoint, storageBoxUser, type ProviderID } from './providers'

type Step = 'pick' | 'details' | 'trust'

/**
 * Where a copy of every backup goes: whose storage it is, what that one needs, and for an SFTP
 * server its identity. Saving writes a test file there, reads it back and deletes it.
 */
export function DestinationDialog({
  open,
  onOpenChange,
  current,
  trouble,
  onSaved,
  onRemove,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  current: BackupTarget | null
  /** Why copies do not arrive there now, as the storage says it. */
  trouble?: string
  onSaved: () => void
  onRemove: () => void
}) {
  const [step, setStep] = useState<Step>(current ? 'details' : 'pick')
  const [d, setD] = useState<Draft>(() => draftOf(current))
  const [advanced, setAdvanced] = useState(() => isUnusual(d))
  const [offered, setOffered] = useState<SFTPHostKey | null>(null)
  // The server answers with another key than the one that was trusted before.
  const [changed, setChanged] = useState(false)
  const [works, flashWorks] = useFlash(2400)
  const [first] = useState(d)
  const guess = current && first.provider
  const same = !!current && JSON.stringify(d) === JSON.stringify(first)
  const provider = providerByID(d.provider)

  const save = useMutation({
    mutationFn: api.putBackupTarget,
    meta: { silent: true }, // shown in the form
    onSuccess: () => {
      onSaved()
      if (same) flashWorks()
      else onOpenChange(false)
    },
    onError: (e) => {
      // Who it is has been settled: what is wrong now is mended in the form.
      setStep('details')
      if (speaksPlain(errorMessage(e))) setAdvanced(true)
      if (provider.kind !== 'sftp' || !/does not match the pinned key/.test(errorMessage(e))) return
      setChanged(true)
      ask.mutate({ host: d.host.trim(), port: d.port })
    },
  })
  // An SFTP server shows its key before anyone signs in; it is trusted once somebody has compared it.
  const ask = useMutation({
    mutationFn: api.sftpHostKey,
    meta: { silent: true },
    onSuccess: (k) => {
      setOffered(k)
      setStep('trust')
    },
  })
  const busy = save.isPending || ask.isPending
  const failed = save.error ?? ask.error
  // Until something is tried or changed, what is known is why the last copy did not arrive.
  const known = same && !works && !save.isSuccess ? trouble : undefined
  const answer = failed ? answerOf(errorMessage(failed)) : known
  const problem = answer && !busy ? (
    <div className="flex flex-col gap-2">
      <ProblemNote problem={storageProblem(answer) ?? { summary: ask.error ? 'It does not answer as an SFTP server does' : save.error ? 'A test file could not be written there and read back' : 'The last copy did not arrive' }} />
      <ErrorDetails text={answer} label="The whole message" />
    </div>
  ) : null

  const edit = (p: Partial<Draft>) => {
    save.reset()
    ask.reset()
    setD((v) => ({ ...v, ...p }))
    if (p.insecure) setAdvanced(true)
  }
  /** Another provider, or the one it has with what is stored. */
  const use = (next: Draft) => {
    edit(next)
    setAdvanced(isUnusual(next))
  }
  const submit = () => {
    ask.reset()
    save.reset()
    if (needsTrust(d)) ask.mutate({ host: d.host.trim(), port: d.port })
    else save.mutate(targetOf(d, current))
  }
  const trust = () => {
    const next = { ...d, hostKey: offered!.hostKey, keyFor: addressOf(d.host, d.port) }
    setD(next)
    save.mutate(targetOf(next, current))
  }

  const head: { title: string; description?: string } =
    step === 'pick'
      ? { title: 'Where Should Copies Go?', description: 'Backups and buckets, encrypted before they leave.' }
      : step === 'details'
        ? { title: current ? 'Copies Elsewhere' : provider.name }
        : changed
          ? { title: 'It Has Another Identity Now', description: 'Trust it only if you know why: it was reinstalled, or it moved. Otherwise somebody else may be answering for it.' }
          : { title: 'Is This Your Server?', description: 'Compare this fingerprint with the one your provider shows. From now on Servera connects to no other.' }

  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title={head.title} description={head.description}>
        <DialogStep step={step}>
          {step === 'pick' ? (
            <div className="-mb-2">
              <PickList label="Storages">
                {PROVIDERS.map((p) => (
                  <Pick
                    key={p.id}
                    mark={<ProviderMark id={p.id} />}
                    title={p.name}
                    note={p.note}
                    onPress={() => {
                      use(withProvider(d, p.id))
                      setStep('details')
                    }}
                  />
                ))}
              </PickList>
            </div>
          ) : step === 'details' ? (
            <Form
              className="flex flex-col gap-5"
              onSend={submit}
            >
              {current && (
                <Field label="Storage" htmlFor="dest-provider">
                  <Select id="dest-provider" value={d.provider} onChange={(e) => use(e.target.value === guess ? draftOf(current) : withProvider(d, e.target.value as ProviderID))}>
                    {PROVIDERS.map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.name}
                      </option>
                    ))}
                  </Select>
                </Field>
              )}
              {provider.kind === 'sftp' ? <Server d={d} stored={hasSecret(d, current)} edit={edit} /> : <Bucket d={d} stored={hasSecret(d, current)} edit={edit} />}
              <Advanced key={d.provider} d={d} edit={edit} open={advanced} onOpen={setAdvanced} />
              {problem}
              {movesFrom(d, current) && <p className="text-body text-fg-muted">The backups of the last two weeks are copied there. What is at the old place stays there.</p>}
              <DialogFooter
                aside={
                  current && (
                    <Button variant="destructive" disabled={busy} onClick={onRemove}>
                      Remove…
                    </Button>
                  )
                }
              >
                {!current && (
                  <Button
                    disabled={busy}
                    onClick={() => {
                      save.reset()
                      ask.reset()
                      setStep('pick')
                    }}
                  >
                    Back
                  </Button>
                )}
                {current && <DialogCancel onClick={() => onOpenChange(false)} />}
                <DoneButton type="submit" variant="primary" loading={busy} done={works} doneLabel="It Works">
                  {!current ? 'Connect' : same ? 'Test' : 'Save'}
                </DoneButton>
              </DialogFooter>
            </Form>
          ) : (
            offered && (
              <Form
                className="flex flex-col gap-5"
                onSend={trust}
              >
                <div>
                  <p className="font-mono text-body break-all">{offered.fingerprint}</p>
                  <p className="mt-1 text-caption break-words text-fg-muted">
                    {offered.type}, {addressOf(d.host, d.port)}
                  </p>
                </div>
                <DialogFooter>
                  <Button disabled={busy} onClick={() => setStep('details')}>
                    Back
                  </Button>
                  <Button type="submit" variant="primary" loading={busy}>
                    Trust
                  </Button>
                </DialogFooter>
              </Form>
            )
          )}
        </DialogStep>
      </DialogContent>
    </DialogRoot>
  )
}

interface Fields {
  d: Draft
  /** A secret is stored that still fits what is written. */
  stored: boolean
  edit: (p: Partial<Draft>) => void
}

const plain = { spellCheck: false, autoCapitalize: 'none', autoComplete: 'off' } as const
const KEEPS = 'Leave it empty to keep the saved one.'

function Server({ d, stored, edit }: Fields) {
  const box = d.provider === 'hetzner'
  const host = (
    <Field label="Host" htmlFor="dest-host" wants={!d.host.trim() && 'Enter the host'} hint={box && !stored ? 'Its SSH Support has to be on in Hetzner’s console.' : undefined} className="min-w-0 flex-1">
      <Input
        id="dest-host"
        {...plain}
        placeholder={box ? 'u123456.your-storagebox.de' : 'backup.example.com'}
        value={d.host}
        onChange={(e) => {
          const next = e.target.value
          // A Storage Box's user is its name: filled in while the field is empty or still holds the guess.
          const guess = box ? storageBoxUser(next) : undefined
          edit({ host: next, ...(guess && (!d.user || d.user === storageBoxUser(d.host)) ? { user: guess } : {}) })
        }}
      />
    </Field>
  )
  return (
    <>
      {box ? (
        host
      ) : (
        <div className="flex gap-3">
          {host}
          <Field label="Port" htmlFor="dest-port" className="w-24">
            <Input id="dest-port" inputMode="numeric" {...plain} value={d.port || ''} onChange={(e) => edit({ port: Number(e.target.value.replace(/\D/g, '').slice(0, 5)) })} />
          </Field>
        </div>
      )}
      <Field label="Username" htmlFor="dest-user" wants={!d.user.trim() && 'Enter the username'}>
        <Input id="dest-user" {...plain} value={d.user} onChange={(e) => edit({ user: e.target.value })} />
      </Field>
      <div className="relative">
        {d.auth === 'password' ? (
          <Field label="Password" htmlFor="dest-password" wants={!stored && !d.password.trim() && 'Enter the password'} hint={stored ? KEEPS : undefined}>
            <Input id="dest-password" type="password" autoComplete="new-password" placeholder={stored ? 'Unchanged' : undefined} value={d.password} onChange={(e) => edit({ password: e.target.value })} />
          </Field>
        ) : (
          <Field label="Private key" htmlFor="dest-key" wants={!stored && !d.privateKey.trim() && 'Paste the key'} hint={stored ? KEEPS : 'OpenSSH or PEM, without a passphrase.'}>
            <Textarea id="dest-key" rows={4} {...plain} className="font-mono text-caption" placeholder={stored ? 'Unchanged' : '-----BEGIN OPENSSH PRIVATE KEY-----'} value={d.privateKey} onChange={(e) => edit({ privateKey: e.target.value })} />
          </Field>
        )}
        <button type="button" className="absolute top-0 right-0 rounded-xs text-body text-fg-muted transition-colors hover:text-fg" onClick={() => edit({ auth: d.auth === 'password' ? 'key' : 'password' })}>
          {d.auth === 'password' ? 'Use a Private Key' : 'Use a Password'}
        </button>
      </div>
    </>
  )
}

const EXAMPLE = { aws: 'eu-central-1', backblaze: 'eu-central-003', wasabi: 'eu-central-1' } as Record<string, string>

function Bucket({ d, stored, edit }: Fields) {
  return (
    <>
      {d.provider === 's3' ? (
        <Field label="Endpoint" htmlFor="dest-endpoint" wants={!d.where.trim() && 'Enter the endpoint'}>
          <Input id="dest-endpoint" {...plain} placeholder="s3.example.com" value={d.where} onChange={(e) => edit(endpointOf(e.target.value))} />
        </Field>
      ) : (
        <Field label={d.provider === 'r2' ? 'Account ID' : 'Region'} htmlFor="dest-where" wants={!d.where.trim() && (d.provider === 'r2' ? 'Enter the ID' : 'Enter the region')} hint={d.where.trim() ? <span className="break-all">{s3Endpoint(d.provider, d.where)}</span> : undefined}>
          <Input id="dest-where" {...plain} placeholder={EXAMPLE[d.provider]} value={d.where} onChange={(e) => edit({ where: e.target.value })} />
        </Field>
      )}
      <Field label="Bucket" htmlFor="dest-bucket" wants={!d.bucket.trim() && 'Enter the bucket'}>
        <Input id="dest-bucket" {...plain} value={d.bucket} onChange={(e) => edit({ bucket: e.target.value })} />
      </Field>
      <Field label="Access key" htmlFor="dest-access" wants={!d.accessKey.trim() && 'Enter the access key'}>
        <Input id="dest-access" {...plain} value={d.accessKey} onChange={(e) => edit({ accessKey: e.target.value })} />
      </Field>
      <Field label="Secret key" htmlFor="dest-secret" wants={!stored && !d.secretKey.trim() && 'Enter the secret key'} hint={stored ? KEEPS : undefined}>
        <Input id="dest-secret" type="password" autoComplete="new-password" placeholder={stored ? 'Unchanged' : undefined} value={d.secretKey} onChange={(e) => edit({ secretKey: e.target.value })} />
      </Field>
    </>
  )
}

/** What most storages leave alone. It is open where something in it is not as usual. */
function Advanced({ d, edit, open, onOpen }: Omit<Fields, 'stored'> & { open: boolean; onOpen: (open: boolean) => void }) {
  // Only what stands on one's own network is ever tried without them: a provider always has both.
  const [without] = useState(d.insecure)
  const own = d.provider === 'sftp' || d.provider === 's3' || without
  const sftp = providerByID(d.provider).kind === 'sftp'
  return (
    <div>
      <button type="button" aria-expanded={open} onClick={() => onOpen(!open)} className="flex items-center gap-1 rounded-xs text-body font-medium text-fg-muted transition-colors hover:text-fg">
        Advanced
        <ChevronRight aria-hidden className={cn('size-4 transition-transform', open && 'rotate-90')} />
      </button>
      {open && (
        <div className="mt-4 flex animate-expand flex-col gap-5">
          <Field label="Folder" htmlFor="dest-prefix">
            <Input id="dest-prefix" {...plain} placeholder="servera" value={d.prefix} onChange={(e) => edit({ prefix: e.target.value })} />
          </Field>
          {d.provider === 's3' && (
            <>
              <Field label="Region" htmlFor="dest-region">
                <Input id="dest-region" {...plain} placeholder="Found by itself" value={d.region} onChange={(e) => edit({ region: e.target.value })} />
              </Field>
              <Toggle title="Path-style addresses" on={d.pathStyle} onChange={(on) => edit({ pathStyle: on })} />
            </>
          )}
          {own && (
            <Toggle
              title={sftp ? 'Skip the identity check' : 'Plain HTTP'}
              note={`For tests on your own network only: anyone in between could read the ${sftp ? 'password' : 'access key'}.`}
              on={d.insecure}
              onChange={(on) => edit({ insecure: on })}
            />
          )}
        </div>
      )}
    </div>
  )
}

const Toggle = ({ title, note, on, onChange }: { title: string; note?: ReactNode; on: boolean; onChange: (on: boolean) => void }) => (
  <div className="flex items-center justify-between gap-4">
    <div className="min-w-0">
      <p className="text-body font-medium">{title}</p>
      {note && <p className={cn('mt-0.5 text-caption', on ? 'text-danger' : 'text-fg-subtle')}>{note}</p>}
    </div>
    <Switch label={title} checked={on} onChange={onChange} />
  </div>
)
