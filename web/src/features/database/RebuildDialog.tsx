import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { Button } from '@/components/ui/Button'
import { Choice } from '@/components/ui/Choice'
import { DialogClose, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { Steps } from '@/components/ui/Steps'
import { api, errorMessage } from '@/lib/api'
import { bytes, pluralize } from '@/lib/format'
import { keys } from '@/lib/queries'
import type { DBVersionInfo, PGVersionInfo } from '@/lib/types'
import type { ServiceContext } from '../service/ServicePage'
import { rebuildState, upgrades, type RebuildState } from './versions'

/** What a rebuild does, in order. While it does, the same lines tick one after another. */
const steps = (size: string, counted = 'Every table is counted on both sides. If one differs, nothing changes.') => [
  'Writes wait until it is done; reads keep working.',
  `Every database is copied (${size}), on the same volume.`,
  counted,
  'It restarts on the copy, within seconds.',
  'The old data stays until you finish, so it can be put back.',
]

/**
 * Moves a Postgres to another version, image or sorting (ADR 0027). It asks for that first, then stays
 * to show how far it is; closed and opened again it is where the rebuild is.
 */
export function RebuildDialog({ ctx, info, readAt, open, onOpenChange }: { ctx: ServiceContext; info: PGVersionInfo; readAt: number; open: boolean; onOpenChange: (open: boolean) => void }) {
  const { name } = ctx.node.service
  const navigate = useNavigate()
  // One that was started here is told to its end; an older one is the row's to tell.
  const [started, setStarted] = useState<string>()
  const rb = info.rebuild
  const now = rebuildState(rb, readAt)
  const state = now?.is === 'running' || (rb && rb.id === started) ? now : undefined
  const held = state ? undefined : heldBack(ctx, info)
  const upgrade = state && rb ? upgrades(rb) : info.targets.some((v) => v !== info.major)
  const title = {
    ask: `${upgrade ? 'Upgrade' : 'Rebuild'} ${name}`,
    running: `${upgrade ? 'Upgrading' : 'Rebuilding'} ${name}`,
    switched: `${name} runs PostgreSQL ${rb?.doc.toMajor}`,
    failed: `The ${upgrade ? 'upgrade' : 'rebuild'} failed`,
  }[state?.is ?? 'ask']
  return (
    <DialogRoot
      open={open}
      onOpenChange={(o) => {
        if (!o && state?.is !== 'running') setStarted(undefined)
        onOpenChange(o)
      }}
    >
      <DialogContent
        size={held ? 'md' : 'lg'}
        title={title}
        // Where there is a choice, it says so itself.
        description={held?.why ?? (state || info.codePoint || info.keepLocale ? undefined : `It sorts text as ${info.collation} now, and by code point after.`)}
      >
        {held ? (
          <DialogFooter>
            <DialogClose asChild>
              <Button>Cancel</Button>
            </DialogClose>
            <Button
              variant="primary"
              onClick={() => {
                onOpenChange(false)
                void navigate({ to: '.', search: (prev: Record<string, unknown>) => ({ ...prev, tab: 'settings' as const, ...held.at }) })
              }}
            >
              {held.show}
            </Button>
          </DialogFooter>
        ) : state && rb ? (
          <Progress state={state} info={info} onAgain={() => setStarted(undefined)} />
        ) : (
          <Ask ctx={ctx} info={info} onStarted={setStarted} />
        )}
      </DialogContent>
    </DialogRoot>
  )
}

/** Why it cannot begin yet, and where that is seen to. Nothing is asked before. */
function heldBack(ctx: ServiceContext, info: PGVersionInfo): { why: string; show: string; at: { section: string; target?: string } } | undefined {
  // Its copy would go on following the old data.
  if (ctx.allServices.some((n) => n.service.standbyOf === ctx.node.service.id))
    return { why: 'Remove its standby first, and add it again after.', show: 'Show Standby', at: { section: 'database', target: 'standby' } }
  if (info.freeBytes > 0 && info.freeBytes < info.needBytes)
    return { why: `The volume has ${bytes(info.freeBytes)} free, and the copy needs ${bytes(info.needBytes)}.`, show: 'Open Storage', at: { section: 'storage' } }
  return undefined
}

function Ask({ ctx, info, onStarted }: { ctx: ServiceContext; info: PGVersionInfo; onStarted: (id: string) => void }) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const qc = useQueryClient()
  const [version, setVersion] = useState(info.targets[0] ?? 'image')
  const [image, setImage] = useState('')
  const [keep, setKeep] = useState(false)
  const own = version === 'image'
  const start = useMutation({
    mutationFn: () => api.dbRebuild(service.id, envId, { ...(own ? { image: image.trim() } : { version }), collation: keep ? 'keep' : 'codepoint' }),
    meta: { silent: true },
    onSuccess: (rb) => {
      onStarted(rb.id)
      qc.setQueryData<DBVersionInfo>(keys.dbVersion(service.id, envId), (i) => i && { ...i, rebuild: rb })
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    e.stopPropagation()
    start.mutate()
  }
  return (
    <form onSubmit={submit}>
      <div className="flex flex-col gap-6">
        <div className="flex flex-col gap-4">
          {info.targets.length > 0 && (
            <div role="radiogroup" aria-label="Version" className="grid gap-2 sm:grid-cols-2">
              {info.targets.map((v, i) => (
                <Choice
                  key={v}
                  on={v === version}
                  onSelect={() => setVersion(v)}
                  title={`PostgreSQL ${v}`}
                  badge={v === info.major ? 'Now' : i === 0 ? 'Newest' : undefined}
                  text={v !== info.major ? `Up from ${info.major}` : info.serveraImage ? 'To sort by code point' : 'With Servera’s extensions'}
                />
              ))}
              <Choice on={own} onSelect={() => setVersion('image')} title="Another image" text="Citus, ParadeDB or your own" />
            </div>
          )}
          {own && (
            <Field label="Image" htmlFor="rebuild-image" hint="Built on the official PostgreSQL image, with every extension this database uses.">
              <Input id="rebuild-image" autoFocus required value={image} onChange={(e) => setImage(e.target.value)} placeholder="ghcr.io/acme/postgres:18" spellCheck={false} autoComplete="off" className="font-mono" />
            </Field>
          )}
        </div>
        {info.keepLocale && (
          <section>
            <h3 className="mb-2.5 text-body font-semibold">Sorting</h3>
            <div role="radiogroup" aria-label="Sorting" className="grid gap-2 sm:grid-cols-2">
              <Choice on={!keep} onSelect={() => setKeep(false)} title="By code point" badge="Recommended" text="The same on every server, after every update" />
              <Choice on={keep} onSelect={() => setKeep(true)} title={`As ${info.keepLocale}`} badge="Now" text="By language; a system update can change it" />
            </div>
          </section>
        )}
        <section>
          <h3 className="mb-2.5 text-body font-semibold">What happens</h3>
          <Steps>{steps(bytes(info.sizeBytes))}</Steps>
        </section>
        {start.error && <ErrorState message={errorMessage(start.error)} />}
      </div>
      <DialogFooter>
        <DialogClose asChild>
          <Button>Cancel</Button>
        </DialogClose>
        <Button type="submit" variant="primary" loading={start.isPending} disabled={own && !image.trim()}>
          {!own && version !== info.major ? 'Upgrade' : 'Rebuild'}
        </Button>
      </DialogFooter>
    </form>
  )
}

function Progress({ state, info, onAgain }: { state: RebuildState; info: PGVersionInfo; onAgain: () => void }) {
  const { doc } = info.rebuild!
  const size = bytes(doc.sizeBytes)
  if (state.is === 'failed') {
    return (
      <>
        <ErrorState message={state.why} />
        {state.after && <p className="mt-2 text-body text-fg-muted">{state.after}</p>}
        <DialogFooter>
          <DialogClose asChild>
            <Button>Close</Button>
          </DialogClose>
          <Button variant="primary" onClick={onAgain}>
            Try Again
          </Button>
        </DialogFooter>
      </>
    )
  }
  const over = state.is === 'switched'
  return (
    <>
      <Steps done={over ? 4 : state.done} busy={!over}>
        {steps(size, over ? `${pluralize(doc.tables, 'table')} and ${pluralize(doc.rows, 'row')}, the same on both sides.` : undefined)}
      </Steps>
      <DialogFooter>
        <DialogClose asChild>
          <Button variant={over ? 'primary' : 'secondary'}>{over ? 'Done' : 'Close'}</Button>
        </DialogClose>
      </DialogFooter>
    </>
  )
}
