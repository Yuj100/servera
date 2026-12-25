import { useEffect, useId, useRef, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Form } from '@/components/ui/Form'
import { Field, Input, Select, Switch, Textarea } from '@/components/ui/Input'
import type { Extension, ViewButton, ViewField } from '@/lib/extensions'
import { StandingMark } from '../Standing'
import type { Presses } from '../usePresses'
import { draftOf, inputOf, wrongWith } from './answers'

/** What a button asks before it does something: its question, and the fields it needs. Whose it is stands at its foot. */
export function PressDialog({
  button,
  row,
  extension,
  presses,
  open,
  onClose,
}: {
  button: ViewButton
  /** What it is about, where it stands on a row. */
  row?: string
  extension: Pick<Extension, 'name' | 'standing'>
  presses: Presses
  open: boolean
  onClose: () => void
}) {
  const fields = button.fields ?? []
  const [draft, setDraft] = useState(() => draftOf(fields))
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [failed, setFailed] = useState<string>()
  const here = useRef(open)
  useEffect(() => {
    here.current = open
    return () => void (here.current = false)
  }, [open])
  const busy = presses.busy(button)
  const late = busy && presses.late(button)
  const send = async () => {
    setFailed(undefined)
    setErrors({})
    const end = await presses.press(button, fields.length > 0 ? inputOf(fields, draft) : undefined, () => here.current)
    if (!here.current) return
    if (end.is === 'done' || end.is === 'changed') return onClose()
    const wrong = end.is === 'failed' ? (end.fields ?? {}) : {}
    setErrors(wrong)
    // An answer about something that is not asked here is said as well.
    setFailed(end.say ?? Object.entries(wrong).find(([id]) => !fields.some((f) => f.id === id))?.[1])
  }
  const said = failed ? <p role="alert" className="text-body text-pretty break-words text-danger">{failed}</p> : late && <p role="status" className="text-body text-fg-muted">Still working on it</p>
  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent title={button.label.replace(/…$/, '')} description={button.confirm && row ? <About row={row}>{button.confirm}</About> : button.confirm || row}>
        <Form className="flex flex-col gap-5" onSend={() => void send()}>
          {fields.map((f) => (
            <Asked
              key={f.id}
              field={f}
              value={draft[f.id]}
              error={errors[f.id]}
              onChange={(v) => {
                setDraft((d) => ({ ...d, [f.id]: v }))
                setErrors(({ [f.id]: _, ...rest }) => rest)
              }}
            />
          ))}
          <DialogFooter
            over={said || undefined}
            aside={
              <span className="flex min-w-0 items-center gap-1.5 text-caption text-fg-muted">
                <StandingMark reviewed={extension.standing.reviewed} label className="size-4" />
                <span className="min-w-0 break-words">{extension.name}</span>
              </span>
            }
          >
            {/* What is under way goes on when this is closed. */}
            <DialogCancel onClick={onClose}>{busy ? 'Close' : 'Cancel'}</DialogCancel>
            <Button type="submit" variant={button.danger ? 'danger' : 'primary'} loading={busy}>
              {button.submit || button.label}
            </Button>
          </DialogFooter>
        </Form>
      </DialogContent>
    </DialogRoot>
  )
}

/** What the question is about, over the question. */
const About = ({ row, children }: { row: string; children: string }) => (
  <>
    <span className="mb-1 block font-medium break-words text-fg">{row}</span>
    {children}
  </>
)

/** One field, by its kind. One that is not known here is asked as text. */
function Asked({ field: f, value, error, onChange }: { field: ViewField; value: string | boolean; error?: string; onChange: (v: string | boolean) => void }) {
  const id = useId()
  if (typeof value === 'boolean') {
    return (
      <div className="flex flex-col gap-2">
        <div className="flex items-center justify-between gap-4">
          <label htmlFor={id} className="min-w-0 text-body font-medium break-words">
            {f.label}
          </label>
          <Switch id={id} label={f.label} checked={value} onChange={onChange} />
        </div>
        {error && (
          <p role="alert" className="text-caption text-danger">
            {error}
          </p>
        )}
      </div>
    )
  }
  const has = { id, value, 'aria-required': f.required || undefined }
  return (
    <Field label={f.label} htmlFor={id} wants={wrongWith(f, value)} error={error}>
      {f.kind === 'lines' ? (
        <Textarea {...has} rows={4} onChange={(e) => onChange(e.target.value)} />
      ) : f.kind === 'choice' ? (
        <Select {...has} onChange={(e) => onChange(e.target.value)}>
          {/* Nothing is chosen for somebody. */}
          {(!f.required || !value) && <option value="">{f.required ? 'Choose' : 'None'}</option>}
          {f.options?.map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </Select>
      ) : (
        <Input {...has} inputMode={f.kind === 'number' ? 'decimal' : undefined} autoComplete="off" className={f.kind === 'number' ? 'max-w-40' : undefined} onChange={(e) => onChange(e.target.value)} />
      )}
    </Field>
  )
}
