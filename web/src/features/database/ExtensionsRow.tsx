import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { Done } from '@/components/ui/DoneButton'
import { SearchField } from '@/components/ui/SearchField'
import { Skeleton } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { useFlash } from '@/lib/motion'
import { keys } from '@/lib/queries'
import type { DBExtension } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import { useCanDeploy, useIsProjectAdmin } from '@/lib/workspace'
import type { ServiceContext } from '../service/ServicePage'
import { Anchor } from '../service/settings/fields'
import { chosen, inShort, isChosen, shelves } from './extensions'
import { sentence } from './format'
import { Refused } from './Refused'
import { useStaged } from './useStaged'
import { useVersion } from './useVersion'

/** What was added to PostgreSQL (ADR 0027); behind it everything the image has, to install or remove. */
export function ExtensionsRow({ ctx }: { ctx: ServiceContext }) {
  const { service, deployment } = ctx.node
  const envId = ctx.environment.id
  const allowed = useCanDeploy(ctx.projectId)
  const running = deployment?.status === 'active'
  const version = useVersion(ctx)
  const [open, setOpen] = useState(false)
  const list = useQuery({ queryKey: keys.dbExtensions(service.id, envId), queryFn: () => api.dbExtensions(service.id, envId), enabled: allowed && running })
  const noVersion = useFailure(version)
  const failure = useFailure(list)
  // What the database cannot be asked now, its version has said already.
  if (!allowed || noVersion) return null
  if (failure) {
    return (
      <Row title="Extensions" note={errorMessage(failure)} tone="danger">
        <Button size="sm" onClick={() => void list.refetch()}>
          Try Again
        </Button>
      </Row>
    )
  }
  const mine = chosen(list.data ?? [])
  const waiting = mine.filter((e) => !e.installed)
  return (
    <>
      <Anchor id="extensions">
        <Row
          title="Extensions"
          note={waiting.length > 0 ? `${inShort(waiting)} ${waiting.length === 1 ? 'waits' : 'wait'} for a deploy` : undefined}
          tone="change"
          value={list.data ? inShort(mine) : running ? <Skeleton className="h-3 w-24 animate-appear" /> : 'Shown while it runs'}
          onPress={list.data ? () => setOpen(true) : undefined}
        />
      </Anchor>
      <DialogRoot open={open} onOpenChange={setOpen}>
        <DialogContent title="Extensions" size="lg" className="h-full sm:h-[80dvh]">
          {list.data && <Shelves ctx={ctx} all={list.data} />}
        </DialogContent>
      </DialogRoot>
    </>
  )
}

function Shelves({ ctx, all }: { ctx: ServiceContext; all: DBExtension[] }) {
  const [q, setQ] = useState('')
  // Those that were there when it opened are on top; one that is installed now stays where it was found.
  const [first] = useState(() => new Set(chosen(all).map((e) => e.name)))
  const found = shelves(all, first, q)
  return (
    <>
      <div className="sticky top-0 z-10 -mt-1 bg-surface pt-1 pb-5">
        <SearchField value={q} onChange={setQ} label="Search extensions" />
      </div>
      {found.map((s) => (
        <section key={s.title} className="mb-6 last:mb-0">
          <h3 className="mb-1 text-caption font-medium text-fg-subtle">{s.title}</h3>
          <ul className="divide-y divide-border">
            {s.items.map((e) => (
              <Extension key={e.name} ctx={ctx} e={e} />
            ))}
          </ul>
        </section>
      ))}
      {found.length === 0 && <p className="py-16 text-center text-body text-fg-muted">No extension like “{q.trim()}”</p>}
    </>
  )
}

function Extension({ ctx, e }: { ctx: ServiceContext; e: DBExtension }) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const qc = useQueryClient()
  const admin = useIsProjectAdmin(ctx.projectId)
  const staged = useStaged(ctx)
  const [asking, setAsking] = useState(false)
  const [done, flash] = useFlash(1800)
  const set = useMutation({
    mutationFn: (install: boolean) => api.dbSetExtension(service.id, envId, e.name, install),
    // Why it could not be done stands in its row.
    meta: { silent: true },
    onSuccess: (r, install) => {
      const installed = !install ? null : r.pendingDeploy ? e.installed : e.version
      qc.setQueryData<DBExtension[]>(keys.dbExtensions(service.id, envId), (list) => list?.map((x) => (x.name === e.name ? { ...x, installed, declared: install } : x)))
      if (r.pendingDeploy) staged()
      else {
        void qc.invalidateQueries({ queryKey: keys.dbExtensions(service.id, envId) })
        if (install) flash()
      }
    },
    onSettled: () => setAsking(false),
  })
  const mine = isChosen(e)
  return (
    <li className="flex items-center gap-4 py-2.5">
      <span className="min-w-0 flex-1">
        <span className="flex flex-wrap items-baseline gap-x-2">
          <span className="text-body font-medium wrap-anywhere">{e.name}</span>
          <span className="text-caption text-fg-subtle">{[e.installed && e.installed !== e.version && `${e.installed} → ${e.version}`, e.preload && 'loads at start'].filter(Boolean).join(' · ')}</span>
        </span>
        {mine && !e.installed ? (
          <span className="mt-0.5 block text-caption text-change">Waiting for a deploy</span>
        ) : (
          e.comment && <span className="mt-0.5 block text-caption text-fg-muted">{sentence(e.comment.replace(/\.$/, ''))}</span>
        )}
        {set.error && <Refused error={set.error} className="mt-0.5" />}
      </span>
      {done ? (
        <Done>Installed</Done>
      ) : (
        admin && (
          <Button size="sm" loading={set.isPending && !asking} onClick={() => (mine ? setAsking(true) : set.mutate(true))}>
            {mine ? 'Remove…' : 'Install'}
          </Button>
        )
      )}
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        title={`Remove ${e.name}?`}
        description={`Its functions and types leave the database${e.preload ? ', and with the next deploy it stops loading at start' : ''}. PostgreSQL refuses while a table uses them.`}
        confirmLabel="Remove"
        danger
        loading={set.isPending}
        onConfirm={() => set.mutate(false)}
      />
    </li>
  )
}
