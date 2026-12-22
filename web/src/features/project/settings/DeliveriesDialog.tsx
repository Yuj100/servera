import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { ShowMore } from '@/components/Pane'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Spinner } from '@/components/ui/Spinner'
import { api, errorMessage } from '@/lib/api'
import { absoluteTime, latency, plainError, relativeTime } from '@/lib/format'
import { keys } from '@/lib/queries'
import type { Webhook, WebhookDelivery, WebhookEventInfo } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import { eventLabel, titleOf } from './webhooks'

const FIRST = 8

/** What a webhook was last sent and what came back: looked at when something did not arrive. */
export function DeliveriesDialog({ webhook, catalog, open, onClose }: { webhook: Webhook; catalog: WebhookEventInfo[]; open: boolean; onClose: () => void }) {
  const { data, error, refetch } = useQuery({
    queryKey: keys.webhookDeliveries(webhook.id),
    queryFn: () => api.webhookDeliveries(webhook.id),
    enabled: open,
    refetchInterval: 5000,
  })
  const failure = useFailure({ data, error })
  const [all, setAll] = useState(false)
  const shown = data && (all || data.length <= FIRST + 1 ? data : data.slice(0, FIRST))
  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent size="lg" title={`Sent to ${titleOf(webhook)}`}>
        {failure ? (
          <ErrorState message={errorMessage(failure)} onRetry={() => void refetch()} />
        ) : !shown ? (
          <Spinner className="mx-auto my-6 size-5 animate-appear" label="Loading" />
        ) : shown.length === 0 ? (
          <p className="pb-2 text-body text-fg-muted">Nothing was sent yet</p>
        ) : (
          <>
            <ul className="-my-2 divide-y divide-border">
              {shown.map((d) => (
                <Delivery key={d.id} d={d} label={eventLabel(d.event, catalog)} />
              ))}
              {data && shown.length < data.length && (
                <li className="-mx-3">
                  <ShowMore left={data.length - shown.length} onPress={() => setAll(true)} />
                </li>
              )}
            </ul>
          </>
        )}
      </DialogContent>
    </DialogRoot>
  )
}

function Delivery({ d, label }: { d: WebhookDelivery; label: string }) {
  return (
    <li className="py-2.5 text-body">
      <div className="flex items-baseline gap-4">
        <span title={d.event} className="min-w-0 flex-1 truncate font-medium">
          {label}
        </span>
        {!d.error && (
          <span className="shrink-0 text-fg-muted tabular-nums">
            {d.statusCode} · {latency(d.durationMs)}
          </span>
        )}
        <time dateTime={d.createdAt} title={absoluteTime(d.createdAt)} className="w-24 shrink-0 text-right text-fg-muted tabular-nums">
          {relativeTime(d.createdAt)}
        </time>
      </div>
      {d.error && (
        <p className="mt-0.5 text-caption break-words text-danger">
          {plainError(d.error)}
          {d.attempts > 1 && ` (tried ${d.attempts} times)`}
        </p>
      )}
    </li>
  )
}
