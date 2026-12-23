import { useId, useState, type ChangeEvent } from 'react'
import { CodeField } from '@/components/code/CodeField'
import { Button } from '@/components/ui/Button'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Form, Wanted } from '@/components/ui/Form'
import { Field, Input, Select } from '@/components/ui/Input'
import { cn } from '@/lib/cn'
import { addRows, NONE } from './edits'
import { refusal } from './problem'
import { collectionId, toKeyWrite } from './redisEdits'
import { EXPIRY_UNITS, textHex, type ExpiryUnit } from './redisKeys'
import { useWriteKey } from './useWriteKey'

/** How long a key stays: a number and its unit, or for good. */
function Expiry({ id, amount, unit, onChange }: { id: string; amount: string; unit: ExpiryUnit; onChange: (amount: string, unit: ExpiryUnit) => void }) {
  return (
    <div className="flex gap-2">
      {unit !== 'never' && (
        <Input id={id} aria-label="Amount" inputMode="numeric" className="tabular-nums" value={amount} onChange={(e) => onChange(e.target.value.replace(/\D/g, ''), unit)} />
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

/** Nothing, or none, would keep it for good, which is a choice of its own. */
const wantsAmount = ({ amount, unit }: { amount: string; unit: ExpiryUnit }) => unit !== 'never' && !Number(amount) && 'Enter how long'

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

/** What a key starts with: a string's value, or the first part of a collection by the names of its columns. */
const FIRST = {
  string: { label: 'String', parts: [['value', 'Value']] },
  hash: { label: 'Hash', parts: [['field', 'Field'], ['value', 'Value']] },
  list: { label: 'List', parts: [['value', 'Item']] },
  set: { label: 'Set', parts: [['member', 'Member']] },
  zset: { label: 'Sorted Set', parts: [['member', 'Member'], ['score', 'Score']] },
} as const
type KeyType = keyof typeof FIRST

function AddKey({ serviceId, envId, onAdded, onClose }: { serviceId: string; envId: string; onAdded: (name: string) => void; onClose: () => void }) {
  const id = useId()
  const [name, setName] = useState('')
  const [type, setType] = useState<KeyType>('string')
  const [first, setFirst] = useState({ value: '', field: '', member: '', score: '' })
  const [expiry, setExpiry] = useState<{ amount: string; unit: ExpiryUnit }>({ amount: '1', unit: 'never' })
  const write = useWriteKey(serviceId, envId)
  const { parts } = FIRST[type]
  const typing = { className: 'font-mono', autoCapitalize: 'off', autoComplete: 'off', spellCheck: false }
  return (
    <Form
      className="flex flex-col gap-5"
      onSend={() => {
        const key = textHex(name)
        const what = type === 'string' ? { key, value: first.value } : toKeyWrite(collectionId(type, key), addRows(NONE, Object.fromEntries(parts.map(([n]) => [n, first[n]]))))
        write.mutate(
          { ...what, op: 'create', ttl: inMs(expiry.amount, expiry.unit) },
          {
            onSuccess: () => {
              onClose()
              onAdded(name)
            },
          },
        )
      }}
    >
      <div className="grid grid-cols-[minmax(0,1fr)_132px] gap-3">
        <Field label="Key" htmlFor={`${id}k`} wants={!name && 'Enter a key'}>
          <Input id={`${id}k`} {...typing} value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field label="Type" htmlFor={`${id}t`}>
          <Select id={`${id}t`} value={type} onChange={(e) => setType(e.target.value as KeyType)}>
            {Object.entries(FIRST).map(([t, { label }]) => (
              <option key={t} value={t}>
                {label}
              </option>
            ))}
          </Select>
        </Field>
      </div>
      {parts.map(([n, label]) => {
        const box = { id: id + n, ...typing, value: first[n], onChange: (e: ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => setFirst((f) => ({ ...f, [n]: e.target.value })) }
        return (
          <Field key={n} label={label} htmlFor={id + n} wants={n !== 'value' && !first[n] && `Enter a ${label.toLowerCase()}`}>
            {n === 'value' ? <CodeField {...box} lang="value" box={cn('max-h-80', parts.length > 1 ? 'min-h-20' : 'min-h-30')} /> : <Input inputMode={n === 'score' ? 'decimal' : undefined} {...box} />}
          </Field>
        )
      })}
      <Field label="Expires after" htmlFor={`${id}e`} wants={wantsAmount(expiry)}>
        <Expiry id={`${id}e`} {...expiry} onChange={(amount, unit) => setExpiry({ amount, unit })} />
      </Field>
      {write.isError && <ErrorState message={refusal(write.error)} />}
      <DialogFooter>
        <DialogCancel onClick={onClose} />
        <Button type="submit" variant="primary" loading={write.isPending}>
          Add
        </Button>
      </DialogFooter>
    </Form>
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
    <Form
      className="flex flex-col gap-5"
      onSend={() => write.mutate({ op: 'expire', key: hex, ttl: inMs(expiry.amount, expiry.unit) }, { onSuccess: onClose })}
    >
      <Wanted wants={wantsAmount(expiry)}>
        <Expiry id={id} {...expiry} onChange={(amount, unit) => setExpiry({ amount, unit })} />
      </Wanted>
      {write.isError && <ErrorState message={refusal(write.error)} />}
      <DialogFooter>
        <DialogCancel onClick={onClose} />
        <Button type="submit" variant="primary" loading={write.isPending}>
          Set
        </Button>
      </DialogFooter>
    </Form>
  )
}
