import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Form } from '@/components/ui/Form'
import { FormError } from '@/components/ui/FormError'
import { Skeleton } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import type { Extension, ExtensionPreview } from '@/lib/extensions'
import { keys } from '@/lib/queries'
import { useFailure } from '@/lib/useFailure'
import { previewQuery } from './preview'
import { Notes } from './ItCan'
import { SettingFields } from './SettingFields'
import { changedPreview, changesOf, filledGroups, settingsIn, wrongSettings, type SettingDraft } from './settings'
import { Standing } from './Standing'

/** A newer version of an extension: only what is different from the one that runs, and what it asks for the first time. */
export function UpdateDialog({ extension: x, open, onClose }: { extension: Extension; open: boolean; onClose: () => void }) {
  // Each opening asks anew.
  const q = useQuery({ ...previewQuery({ extension: x.id }), enabled: open, gcTime: 0 })
  const failure = useFailure(q)
  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent title={`Update ${x.name}${q.data ? ` to ${q.data.version}` : ''}`}>
        {q.data ? (
          <Changes extension={x} preview={q.data} onClose={onClose} />
        ) : failure ? (
          <ErrorState message={errorMessage(failure)} onRetry={() => void q.refetch()} />
        ) : (
          <div role="status" aria-label="Loading" className="flex animate-appear flex-col gap-4 py-2">
            <Skeleton className="h-3 w-40" />
            <Skeleton className="h-3 w-56" />
          </div>
        )}
      </DialogContent>
    </DialogRoot>
  )
}

function Changes({ extension: x, preview: p, onClose }: { extension: Extension; preview: ExtensionPreview; onClose: () => void }) {
  const qc = useQueryClient()
  const [draft, setDraft] = useState<SettingDraft>({})
  const [changed, setChanged] = useState(false)
  const { queryKey } = previewQuery({ extension: x.id })
  const update = useMutation({
    mutationFn: () => api.updateExtension(x.id, { consent: p.consent, settings: changesOf(p.settings, draft) }),
    meta: { silent: true }, // shown in the dialog
    onSuccess: (now) => {
      qc.setQueryData(keys.extension(x.id), now)
      void qc.invalidateQueries({ queryKey: keys.extensions })
      onClose()
    },
    onError: async (e) => {
      const now = changedPreview(e)
      if (!now) return
      if (now === true) await qc.refetchQueries({ queryKey })
      else qc.setQueryData(queryKey, now)
      setChanged(true)
    },
  })
  const wrong = wrongSettings(update.error)
  // What it was told before stays.
  const asked = [...p.settings, ...filledGroups(p.settings).flatMap((g) => settingsIn(p.settings, g).map((s) => ({ ...s, label: `${g}: ${s.label}` })))].filter((s) => s.required && !s.set && !s.value)
  return (
    <Form className="flex flex-col gap-5" onSend={() => update.mutate()}>
      <div className="flex flex-col items-start gap-4">
        <Standing standing={p.standing} />
        {changed && (
          <p role="alert" className="text-body text-pretty text-warning">
            It changed while you were here, so nothing was updated. This is what is different now.
          </p>
        )}
        {(p.changes?.length ?? 0) > 0 && (
          <dl className="flex w-full flex-col gap-3.5 text-body">
            {p.changes!.map((c) => (
              <div key={c.what}>
                <dt className="font-medium break-words">{c.what}</dt>
                <dd className="mt-0.5 wrap-anywhere text-fg-muted">
                  {c.from && c.to ? (
                    <>
                      {c.from} <span aria-hidden>→</span>
                      <span className="sr-only">becomes</span> <span className="text-fg">{c.to}</span>
                    </>
                  ) : c.to ? (
                    <>
                      New: <span className="text-fg">{c.to}</span>
                    </>
                  ) : (
                    <>No longer: {c.from}</>
                  )}
                </dd>
              </div>
            ))}
          </dl>
        )}
        {p.notes.length > 0 && <Notes notes={p.notes} />}
      </div>
      <SettingFields
        settings={asked}
        draft={draft}
        errors={wrong}
        onChange={(name, value) => {
          setDraft((d) => ({ ...d, [name]: value }))
          if (update.error) update.reset()
        }}
      />
      {update.error && !wrong && !changedPreview(update.error) && <FormError error={update.error} />}
      <DialogFooter>
        <DialogCancel onClick={onClose} />
        <Button type="submit" variant="primary" loading={update.isPending}>
          Update
        </Button>
      </DialogFooter>
    </Form>
  )
}
