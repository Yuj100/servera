import { useId, useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input, Select, Textarea } from '@/components/ui/Input'
import { errorMessage } from '@/lib/api'
import { EXPIRY_UNITS, textHex, type ExpiryUnit } from './redisKeys'
import { useWriteKey } from './useWriteKey'

/** How long a key stays: a number and its unit, or for good. */
function Expiry({ id, amount, unit, onChange }: { id: string; amount: string; unit: ExpiryUnit; onChange: (amount: string, unit: ExpiryUnit) => void }) {
  return (
    <div className="flex gap-2">
      {unit !== 'never' && (
        <Input id={id} aria-label="Amount" inputMode="numeric" className="tabular-nums" required value={amount} onChange={(e) => onChange(e.target.value.replace(/\D/g, ''), unit)} />
      )}
      <Select id={unit === 'never' ? id : undefined} aria-label="Unit" value={unit} onChange={(e) => onChange(amount || '1', e.target.value as ExpiryUnit)}>
        {EXPIRY_UNITS.map((u) => (
          <option key={u.value} value={u.value}>
            {u.label}
          </option>
        ))}
      </Select>
    </div>
  )
}

const inMs = (amount: string, unit: ExpiryUnit) => Number(amount) * EXPIRY_UNITS.find((u) => u.value === unit)!.ms

export function AddKeyDialog({ open, onOpenChange, serviceId, envId, onAdded }: { open: boolean; onOpenChange: (open: boolean) => void; serviceId: string; envId: string; onAdded: (name: string) => void }) {
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Add Key">
        <AddKey serviceId={serviceId} envId={envId} onAdded={onAdded} onClose={() => onOpenChange(false)} />
      </DialogContent>
    </DialogRoot>
  )
}

function AddKey({ serviceId, envId, onAdded, onClose }: { serviceId: string; envId: string; onAdded: (name: string) => void; onClose: () => void }) {
  const id = useId()
  const [name, setName] = useState('')
  const [value, setValue] = useState('')
  const [expiry, setExpiry] = useState<{ amount: string; unit: ExpiryUnit }>({ amount: '1', unit: 'never' })
  const write = useWriteKey(serviceId, envId)
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        write.mutate(
          { op: 'create', key: textHex(name), value, ttl: inMs(expiry.amount, expiry.unit) },
          {
            onSuccess: () => {
              toast.success(`${name} added`)
              onClose()
              onAdded(name)
            },
          },
        )
      }}
    >
      <Field label="Key" htmlFor={`${id}k`}>
        <Input id={`${id}k`} className="font-mono" autoCapitalize="off" autoComplete="off" spellCheck={false} value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field label="Value" htmlFor={`${id}v`}>
        <Textarea id={`${id}v`} rows={5} className="font-mono" autoCapitalize="off" autoComplete="off" spellCheck={false} value={value} onChange={(e) => setValue(e.target.value)} />
      </Field>
      <Field label="Expires after" htmlFor={`${id}e`}>
        <Expiry id={`${id}e`} {...expiry} onChange={(amount, unit) => setExpiry({ amount, unit })} />
      </Field>
      {write.isError && <ErrorState message={errorMessage(write.error)} />}
      <DialogFooter>
        <Button onClick={onClose}>Cancel</Button>
        <Button type="submit" variant="primary" loading={write.isPending} disabled={!name}>
          Add
        </Button>
      </DialogFooter>
    </form>
  )
}

export function ExpiryDialog({ open, onOpenChange, serviceId, envId, hex, ttl }: { open: boolean; onOpenChange: (open: boolean) => void; serviceId: string; envId: string; hex: string; ttl: number }) {
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Set Expiry">
        <SetExpiry serviceId={serviceId} envId={envId} hex={hex} ttl={ttl} onClose={() => onOpenChange(false)} />
      </DialogContent>
    </DialogRoot>
  )
}

function SetExpiry({ serviceId, envId, hex, ttl, onClose }: { serviceId: string; envId: string; hex: string; ttl: number; onClose: () => void }) {
  const id = useId()
  const [expiry, setExpiry] = useState<{ amount: string; unit: ExpiryUnit }>(() => {
    if (ttl < 0) return { amount: '1', unit: 'hours' }
    const unit = [...EXPIRY_UNITS].reverse().find((u) => u.ms > 0 && ttl >= u.ms) ?? EXPIRY_UNITS[1]
    return { amount: String(Math.max(1, Math.round(ttl / unit.ms))), unit: unit.value }
  })
  const write = useWriteKey(serviceId, envId)
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        write.mutate({ op: 'expire', key: hex, ttl: inMs(expiry.amount, expiry.unit) }, { onSuccess: onClose })
      }}
    >
      <Expiry id={id} {...expiry} onChange={(amount, unit) => setExpiry({ amount, unit })} />
      {write.isError && <ErrorState message={errorMessage(write.error)} />}
      <DialogFooter>
        <Button onClick={onClose}>Cancel</Button>
        <Button type="submit" variant="primary" loading={write.isPending}>
          Set
        </Button>
      </DialogFooter>
    </form>
  )
}
