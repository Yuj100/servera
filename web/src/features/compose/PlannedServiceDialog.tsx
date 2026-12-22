import { Link } from '@tanstack/react-router'
import { useState, type ReactNode } from 'react'
import { ActionRow, Group, Groups, Row } from '@/components/Pane'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { Switch } from '@/components/ui/Input'
import { Segmented } from '@/components/ui/Tabs'
import { cn } from '@/lib/cn'
import type { ComposeChoice, ComposePublic, ComposeService, ComposeVariable } from '@/lib/types'
import { becomes, capital, isMissed, missingImage, nameOf } from './composeText'
import { madeHere } from './values'

const SECRET = /(password|passwd|secret|token|_key$|^key$|apikey|api_key|private)/i

/** What will be set for one service of the file, and the two things a person may decide about it. */
export function PlannedServiceDialog({
  service,
  variables,
  typed,
  onChoose,
  onClose,
}: {
  service?: ComposeService
  /** The file's own variables, and what was typed for them. */
  variables: ComposeVariable[]
  typed: Record<string, string>
  onChoose: (c: ComposeChoice) => void
  onClose: () => void
}) {
  // Kept while the dialog leaves, so it does not go empty first.
  const [last, setLast] = useState(service)
  if (service && service !== last) setLast(service)
  const s = service ?? last
  return (
    <DialogRoot open={!!service} onOpenChange={(o) => !o && onClose()}>
      {s && (
        <DialogContent title={nameOf(s)} size="lg">
          <Groups className="gap-8">
            <Setup s={s} onChoose={onChoose} />
            <Variables key={s.name} s={s} file={variables} typed={typed} />
            <Behind s={s} />
          </Groups>
        </DialogContent>
      )}
    </DialogRoot>
  )
}

function Setup({ s, onChoose }: { s: ComposeService; onChoose: (c: ComposeChoice) => void }) {
  const bucket = s.database === 'bucket'
  const volumes = s.volumes ?? []
  // A build has no image to run yet, and a bucket is reached through the storage's own address.
  const reached = !s.build && !(s.managed && bucket)
  const limits = [s.cpus ? `${s.cpus} CPU` : '', s.memoryMB ? `${s.memoryMB} MB` : ''].filter(Boolean).join(' · ')
  return (
    <Group>
      {s.database && !s.build && (
        <Row title={bucket ? 'Servera Bucket' : 'Managed Database'} note={s.managed ? undefined : `Runs ${s.image} as it is, without backups`} value={s.managed && !bucket ? becomes(s) : undefined}>
          <Switch
            label={bucket ? 'Servera bucket' : 'Managed database'}
            checked={s.managed}
            // A database has no domain: what was public over HTTP starts private.
            onChange={(managed) => onChoose({ managed, public: managed && s.public === 'domain' ? '' : undefined })}
          />
        </Row>
      )}
      {!s.managed && !s.build && !s.database && (
        <Fact label="Image" note={<ImageFault s={s} />}>
          {s.image}
        </Fact>
      )}
      {s.build && (
        <Row
          title="Repository"
          note={`Connect it after the import${s.build.context && s.build.context !== '.' ? `, with ${s.build.context} as its root directory` : ''}`}
          tone="warning"
        />
      )}
      {reached && (
        <Row title="Address" className="max-sm:[&>:first-child]:basis-full">
          <Segmented<ComposePublic>
            label="Address"
            value={s.public}
            onChange={(v) => onChoose({ public: v })}
            options={[...(s.managed ? [] : [{ value: 'domain' as const, label: 'Domain' }]), { value: 'tcp', label: 'TCP Proxy' }, { value: '', label: 'Private' }]}
          />
        </Row>
      )}
      {!s.managed && !!s.port && <Fact label="Port">{s.port}</Fact>}
      {s.startCommand && <Fact label="Start Command">{s.startCommand.replace(/^exec /, '')}</Fact>}
      {s.healthcheckPath && <Fact label="Health Check">{s.healthcheckPath}</Fact>}
      {(s.replicas ?? 0) > 1 && <Fact label="Replicas">{s.replicas}</Fact>}
      {limits && <Fact label="Limits">{limits}</Fact>}
      {!s.managed && s.restart && s.restart !== 'always' && s.restart !== 'unless-stopped' && <Fact label="Restart">{s.restart}</Fact>}
      {s.user && <Fact label="User">{s.user}</Fact>}
      {s.workingDir && <Fact label="Working Directory">{s.workingDir}</Fact>}
      {!!s.shmSizeMB && <Fact label="Shared Memory">{s.shmSizeMB} MB</Fact>}
      {volumes.map((v) => (
        <Fact key={v.path} label="Volume" note={v.bind && `Starts empty: ${v.source} stays behind`}>
          {v.path}
        </Fact>
      ))}
    </Group>
  )
}

/** Why an image cannot be pulled, and where a private one gets its registry. */
function ImageFault({ s }: { s: ComposeService }) {
  const why = missingImage(s)?.why
  if (!why) return null
  if (!why.startsWith('its registry')) return capital(why)
  return (
    <>
      Its registry does not have it. For a private image, add the registry in{' '}
      {/* Beside this page, which holds a file that is not saved anywhere. */}
      <Link to="/settings/$pane" params={{ pane: 'sources' }} target="_blank" className="underline underline-offset-2">
        Sources
      </Link>
      .
    </>
  )
}

/** A setting that is only read here: as it is written, on more lines when it is long. */
function Fact({ label, note, children }: { label: string; note?: ReactNode; children: ReactNode }) {
  return (
    <div className="px-5 py-3.5">
      <div className="flex min-h-6 items-baseline justify-between gap-6">
        <span className="shrink-0 text-body font-medium">{label}</span>
        <span className="min-w-0 text-right font-mono text-caption break-words text-fg-muted">{children}</span>
      </div>
      {note && <p className="mt-0.5 text-caption text-warning empty:hidden">{note}</p>}
    </div>
  )
}

const FIRST = 6

function Variables({ s, file, typed }: { s: ComposeService; file: ComposeVariable[]; typed: Record<string, string> }) {
  const [all, setAll] = useState(false)
  const rewritten = new Map((s.rewrites ?? []).map((r) => [r.variable, r.from]))
  const vars = Object.entries(s.variables).sort(([a], [b]) => a.localeCompare(b))
  if (vars.length === 0) return null
  const shown = all || vars.length <= FIRST + 1 ? vars : vars.slice(0, FIRST)
  return (
    <Group title="Variables">
      {shown.map(([k, v]) => (
        <VariableRow key={k} name={k} value={v} was={rewritten.get(k)} open={file.find((x) => v === `\${${x.name}}` && !typed[x.name]?.trim())} />
      ))}
      {shown.length < vars.length && <ActionRow onPress={() => setAll(true)}>Show {vars.length - shown.length} More</ActionRow>}
    </Group>
  )
}

/** A variable as the service gets it. A secret is hidden until it is pressed; a changed one says what it was. */
function VariableRow({ name, value, was, open }: { name: string; value: string; was?: string; open?: ComposeVariable }) {
  const [shown, setShown] = useState(false)
  const secret = SECRET.test(name)
  return (
    <div className="flex items-baseline justify-between gap-6 px-5 py-3.5 text-caption">
      <span className="min-w-0 shrink-0 font-mono font-medium break-all max-sm:shrink">{name}</span>
      {open ? (
        <span className={cn('shrink-0', madeHere(open) ? 'text-fg-muted' : 'text-warning')}>{madeHere(open) ? 'Generated' : 'Needs a value'}</span>
      ) : secret && value && !shown && !value.includes('${') ? (
        <button type="button" onClick={() => setShown(true)} aria-label={`Show ${name}`} className="shrink-0 text-fg-muted transition-colors hover:text-fg">
          ••••••••
        </button>
      ) : (
        <span className="min-w-0 text-right font-mono break-all text-fg-muted" title={was !== undefined && !secret ? `${was} in the file` : undefined}>
          {value || '""'}
        </span>
      )}
    </div>
  )
}

/** What of the file does not come along: what is missed, each with why, and in one line what is not. */
function Behind({ s }: { s: ComposeService }) {
  // A build, a missing image and a directory are said in their own rows.
  const left = (s.notCarried ?? []).filter((n) => !/^(build: |image |host directory )/.test(n.what))
  if (left.length === 0) return null
  const lost = left.filter(isMissed)
  const moot = left.filter((n) => !isMissed(n))
  return (
    <Group title={lost.length > 0 ? 'Stays behind' : undefined}>
      {lost.map((n) => (
        <Row key={n.what} title={capital(n.what)} note={capital(n.why)} />
      ))}
      {moot.length > 0 && (
        <p className="px-5 py-3.5 text-caption text-fg-muted">
          Not needed here:{' '}
          {moot.map((n, i) => (
            <span key={n.what} title={capital(n.why)}>
              {i > 0 && ', '}
              {n.what}
            </span>
          ))}
        </p>
      )}
    </Group>
  )
}
