import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ActionRow, EmptyRow } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { DialogStep } from '@/components/ui/DialogStep'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { ErrorState } from '@/components/ui/EmptyState'
import { Form } from '@/components/ui/Form'
import { Field, Input } from '@/components/ui/Input'
import { OptionList } from '@/components/ui/PickList'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { Spinner } from '@/components/ui/Spinner'
import { Ext } from '@/components/ui/Steps'
import { api, errorMessage } from '@/lib/api'
import { keys, meQuery, publishQuery, useIsAdmin } from '@/lib/queries'
import { sentence } from '@/lib/sentence'
import type { PublishState } from '@/lib/types'
import { opens, publishStep, publishToken, tokenTrouble } from './publish'

/**
 * Says that nothing here is open to anyone yet, and opens it (ADR 0113): the line above what the
 * addresses can be added to, on a private installation only.
 */
export function PublishRow() {
  const isPrivate = useQuery(meQuery).data?.door === 'none'
  const admin = useIsAdmin()
  const [dialog, setDialog] = useState({ open: false, n: 0 })
  // It stays while the dialog says how it went: by then the installation is not private any more.
  if (!isPrivate && !dialog.open) return null
  return (
    <>
      {isPrivate && (
        <EmptyRow
          action={
            admin && (
              <Button variant="primary" size="sm" onClick={() => setDialog((x) => ({ open: true, n: x.n + 1 }))}>
                Publish…
              </Button>
            )
          }
        >
          On this computer only
        </EmptyRow>
      )}
      {admin && <PublishDialog key={dialog.n} open={dialog.open} onOpenChange={(open) => setDialog((x) => ({ ...x, open }))} />}
    </>
  )
}

/** The way back, where it was published from here. */
export function StopPublishingRow() {
  const qc = useQueryClient()
  const st = useQuery({ ...publishQuery, enabled: useQuery(meQuery).data?.door === 'cloudflare' }).data
  const [asking, setAsking] = useState(false)
  const stop = useMutation({
    mutationFn: api.unpublish,
    onSuccess: (next) => {
      setAsking(false)
      qc.setQueryData(keys.publish, next)
      void qc.invalidateQueries()
    },
  })
  if (!st?.canStop) return null
  return (
    <>
      <ActionRow onPress={() => setAsking(true)}>Stop Publishing…</ActionRow>
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        title="Stop Publishing?"
        description="Your apps and the dashboard open on this computer only again, at the addresses they had. Servera removes their DNS records and the tunnel at Cloudflare."
        confirmLabel="Stop Publishing"
        danger
        loading={stop.isPending}
        onConfirm={() => stop.mutate()}
      />
    </>
  )
}

const intro = 'Your apps open to everyone at your own domain. Visitors come through your own Cloudflare account; nothing has to be opened on your router.'

function PublishDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const q = useQuery({ ...publishQuery, enabled: open, refetchInterval: (x) => (x.state.data?.door === 'cloudflare' && !x.state.data.open ? 2000 : false) })
  const [replacing, setReplacing] = useState(false)
  const st = q.data
  const step = !st ? 'loading' : replacing ? 'token' : publishStep(st)
  const close = () => onOpenChange(false)
  const done = step === 'opening' && st?.open
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent size="lg" title={step !== 'opening' ? 'Publish' : done ? 'Published' : 'Opening…'} description={step === 'token' ? intro : undefined}>
        <DialogStep step={step}>
          {!st ? (
            q.error ? (
              <ErrorState message={errorMessage(q.error)} onRetry={() => void q.refetch()} />
            ) : (
              <SkeletonRows rows={3} />
            )
          ) : step === 'token' ? (
            <Token trouble={replacing ? undefined : tokenTrouble(st)} onCancel={replacing ? () => setReplacing(false) : close} onSaved={() => setReplacing(false)} />
          ) : step === 'domain' ? (
            <ChooseDomain st={st} onReplace={() => setReplacing(true)} onCancel={close} />
          ) : (
            <Opening st={st} onClose={close} />
          )}
        </DialogStep>
      </DialogContent>
    </DialogRoot>
  )
}

function Token({ trouble, onCancel, onSaved }: { trouble?: string; onCancel: () => void; onSaved: () => void }) {
  const qc = useQueryClient()
  const [token, setToken] = useState('')
  const save = useMutation({
    mutationFn: async () => {
      qc.setQueryData(keys.cloudflare, await api.saveCloudflare(token.trim()))
      qc.setQueryData(keys.publish, await api.publishState())
    },
    meta: { silent: true }, // shown in the form
    onSuccess: () => {
      setToken('')
      onSaved()
    },
  })
  const wrong = save.error ? errorMessage(save.error) : trouble && sentence(trouble)
  return (
    <Form className="flex flex-col gap-5" onSend={() => save.mutate()}>
      <Field
        label="API token"
        htmlFor="publish-token"
        wants={!token.trim() && 'Paste the token'}
        hint={
          <>
            <Ext href={publishToken}>Create one in Cloudflare</Ext> with Zone Read, DNS Edit and Cloudflare Tunnel Edit. The domain has to be at Cloudflare.
          </>
        }
      >
        <Input id="publish-token" type="password" autoComplete="off" spellCheck={false} value={token} aria-invalid={!!save.error} onChange={(e) => setToken(e.target.value)} />
      </Field>
      {wrong && !save.isPending && <ErrorState message={wrong} />}
      <DialogFooter>
        <DialogCancel onClick={onCancel} />
        <Button type="submit" variant="primary" loading={save.isPending}>
          Continue
        </Button>
      </DialogFooter>
    </Form>
  )
}

function ChooseDomain({ st, onReplace, onCancel }: { st: PublishState; onReplace: () => void; onCancel: () => void }) {
  const qc = useQueryClient()
  const usable = st.zones.filter((z) => !z.problem)
  const [domain, setDomain] = useState(usable[0]?.name)
  const publish = useMutation({
    mutationFn: (name: string) => api.publish(name),
    meta: { silent: true }, // shown in the form
    onSuccess: (next) => {
      qc.setQueryData(keys.publish, next)
      void qc.invalidateQueries()
    },
  })
  return (
    <Form className="flex flex-col gap-5" onSend={() => domain && publish.mutate(domain)}>
      {st.zones.length > 1 && usable.length > 0 && (
        <OptionList
          label="Domain"
          value={domain}
          onChange={(v) => {
            publish.reset()
            setDomain(v)
          }}
          options={usable.map((z) => ({ value: z.name, title: z.name }))}
        />
      )}
      {st.zones
        .filter((z) => z.problem)
        .map((z) => (
          <p key={z.name} className="text-body text-fg-muted">
            {z.name}: {z.problem}
          </p>
        ))}
      {domain && (
        <div>
          <Hosts st={st} domain={domain} />
          <p className="mt-3 text-caption text-fg-muted">Everyone can open these. The dashboard asks for a sign-in.</p>
        </div>
      )}
      {publish.error && <ErrorState message={errorMessage(publish.error)} />}
      <DialogFooter
        aside={
          <Button variant="ghost" onClick={onReplace}>
            Replace Token…
          </Button>
        }
      >
        <DialogCancel onClick={onCancel} />
        <Button type="submit" variant="primary" disabled={!domain} loading={publish.isPending}>
          Publish
        </Button>
      </DialogFooter>
    </Form>
  )
}

/** What opens, each at its address: a link once it leads somewhere. */
function Hosts({ st, domain, links }: { st: PublishState; domain?: string; links?: boolean }) {
  return (
    <dl className="grid max-h-[284px] grid-cols-[minmax(0,auto)_minmax(0,1fr)] gap-x-6 gap-y-2.5 overflow-y-auto text-body">
      {opens(st, domain).map((o) => (
        <div key={o.host} className="contents">
          <dt className="truncate text-fg-muted">{o.name}</dt>
          <dd className="min-w-0 wrap-anywhere">
            {links ? (
              <a href={`https://${o.host}`} target="_blank" rel="noreferrer noopener" className="font-medium hover:underline">
                {o.host}
              </a>
            ) : (
              <span className="font-medium">{o.host}</span>
            )}
            {o.teamOnly && <span className="text-fg-muted"> · team only</span>}
          </dd>
        </div>
      ))}
    </dl>
  )
}

function Opening({ st, onClose }: { st: PublishState; onClose: () => void }) {
  return (
    <div className="flex flex-col gap-5">
      <Hosts st={st} links={st.open} />
      <p role="status" className="flex items-center gap-2 text-body text-fg-muted">
        {st.open ? <DrawnCheck className="text-success" /> : <Spinner className="size-4" label="" />}
        {st.open ? 'Open to everyone' : st.problem ? sentence(st.problem) : 'Cloudflare takes up to a few minutes for a new name.'}
      </p>
      <DialogFooter>
        <DialogCancel onClick={onClose}>{st.open ? 'Done' : 'Close'}</DialogCancel>
      </DialogFooter>
    </div>
  )
}
