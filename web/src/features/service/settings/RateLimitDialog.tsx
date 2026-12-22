import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { Field, Select } from '@/components/ui/Input'
import { api } from '@/lib/api'
import { RATE_WINDOWS } from '@/lib/rateLimit'
import type { Domain } from '@/lib/types'
import { wholeNumber } from './checks'
import { DialogForm, NumberField } from './DialogForm'
import { useDomainChange } from './useDomain'

const check = wholeNumber(1, 1_000_000)

/** How many requests one visitor's address may make to a domain (ADR 0063). */
export function RateLimitDialog({ d, open, onClose }: { d: Domain; open: boolean; onClose: () => void }) {
  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent title="Rate Limit" description={`What one visitor may ask of ${d.hostname}. More is answered with 429.`}>
        <LimitForm d={d} onDone={onClose} />
      </DialogContent>
    </DialogRoot>
  )
}

function LimitForm({ d, onDone }: { d: Domain; onDone: () => void }) {
  const [requests, setRequests] = useState(String(d.rateLimit?.requests ?? 100))
  const [per, setPer] = useState(d.rateLimit?.windowSeconds ?? 60)
  // A window set through the API that the list does not offer stays as it is, not a different one.
  const windows = RATE_WINDOWS.some((w) => w.seconds === per) ? RATE_WINDOWS : [...RATE_WINDOWS, { seconds: per, label: `${per} seconds`, short: `${per}s` }]
  const set = useDomainChange((limit: { requests: number; windowSeconds: number }) => api.setDomainRateLimit(d.id, limit), { silent: true })
  // Removing answers in the menu's own way: a toast when it fails.
  const remove = useDomainChange(() => api.setDomainRateLimit(d.id, { requests: 0, windowSeconds: 0 }))
  return (
    <DialogForm
      disabled={!requests || !!check(requests)}
      onDone={onDone}
      onSubmit={() => set.mutateAsync({ requests: Number(requests), windowSeconds: per })}
      extra={
        d.rateLimit && (
          <Button variant="destructive" loading={remove.isPending} onClick={() => remove.mutate(undefined, { onSuccess: onDone })}>
            Remove Limit
          </Button>
        )
      }
    >
      <div className="grid grid-cols-2 items-start gap-3">
        <NumberField label="Requests" value={requests} onChange={setRequests} check={check} />
        <Field label="Per" htmlFor="limit-per">
          <Select id="limit-per" value={per} onChange={(e) => setPer(Number(e.target.value))}>
            {windows.map((w) => (
              <option key={w.seconds} value={w.seconds}>
                {w.label.charAt(0).toUpperCase() + w.label.slice(1)}
              </option>
            ))}
          </Select>
        </Field>
      </div>
    </DialogForm>
  )
}
