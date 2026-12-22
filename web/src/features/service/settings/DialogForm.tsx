import { useMutation } from '@tanstack/react-query'
import { useId, useState, type InputHTMLAttributes, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogClose, DialogFooter } from '@/components/ui/Dialog'
import { Field, Input, Switch } from '@/components/ui/Input'
import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import type { Check } from './checks'
import { useSettings } from './useSettings'

/**
 * The inside of a dialog that sets something: its fields, why it could not be saved, and its two
 * buttons. It stands inside DialogContent, so it opens filled with what is stored each time. Who may
 * not change settings reads it.
 */
export function DialogForm({
  submit = 'Save',
  disabled,
  wrong,
  removal,
  onSubmit,
  onDone,
  children,
}: {
  submit?: string
  /** Nothing is filled in yet. */
  disabled?: boolean
  /** Something in it cannot be used: its field says why when the button is pressed. */
  wrong?: boolean
  /** Takes away what the dialog sets, at the other end: "Remove Schedule". */
  removal?: { label: string; run: () => Promise<unknown> }
  onSubmit: () => Promise<unknown>
  onDone: () => void
  children: ReactNode
}) {
  const { canEdit } = useSettings()
  const send = useMutation({ mutationFn: onSubmit, meta: { silent: true }, onSuccess: onDone })
  const remove = useMutation({ mutationFn: async () => removal?.run(), meta: { silent: true }, onSuccess: onDone })
  const busy = send.isPending || remove.isPending
  const error = send.error ?? remove.error
  if (!canEdit)
    return (
      <div className="flex flex-col gap-5">
        {/* Read, not filled in: what a field holds is not faded. */}
        <fieldset disabled className="contents [&_input]:opacity-100! [&_input]:placeholder:text-fg-muted">
          {children}
        </fieldset>
        <DialogFooter>
          <DialogClose asChild>
            <Button>Done</Button>
          </DialogClose>
        </DialogFooter>
      </div>
    )
  return (
    <form
      className="flex flex-col gap-5"
      // What was refused is not what is typed now.
      onInput={() => {
        if (send.isError) send.reset()
      }}
      onSubmit={(e) => {
        e.preventDefault()
        // React carries the event to a form around the dialog's trigger.
        e.stopPropagation()
        if (disabled || busy) return
        if (wrong) {
          // A field says it once it is left, and the first that does has the keyboard again.
          const form = e.currentTarget
          if (document.activeElement instanceof HTMLInputElement) document.activeElement.blur()
          requestAnimationFrame(() => form.querySelector<HTMLElement>('[aria-invalid=true]')?.focus())
          return
        }
        remove.reset()
        send.mutate()
      }}
    >
      {children}
      {error && (
        <p role="alert" className="text-caption break-words text-danger">
          {errorMessage(error)}
        </p>
      )}
      <DialogFooter
        aside={
          removal && (
            <Button
              variant="destructive"
              disabled={send.isPending}
              loading={remove.isPending}
              onClick={() => {
                send.reset()
                remove.mutate()
              }}
            >
              {removal.label}
            </Button>
          )
        }
      >
        <DialogClose asChild>
          <Button>Cancel</Button>
        </DialogClose>
        <Button type="submit" variant="primary" disabled={disabled || remove.isPending} loading={send.isPending}>
          {submit}
        </Button>
      </DialogFooter>
    </form>
  )
}

/** Text in a dialog. What is wrong with it is said when it is left or Enter is pressed, not while it is typed. */
export function TextField({
  label,
  value,
  onChange,
  check,
  hint,
  mono,
  ...input
}: {
  label: string
  value: string
  onChange: (text: string) => void
  check?: Check
  hint?: ReactNode
  mono?: boolean
} & Pick<InputHTMLAttributes<HTMLInputElement>, 'placeholder' | 'inputMode' | 'autoFocus'>) {
  const id = useId()
  const [done, setDone] = useState(false)
  const wrong = done && value.trim() ? check?.(value.trim()) : undefined
  return (
    <Field label={label} htmlFor={id} hint={hint} error={wrong}>
      <Input
        id={id}
        spellCheck={false}
        autoComplete="off"
        autoCapitalize="none"
        className={cn(mono && 'font-mono')}
        value={value}
        aria-invalid={!!wrong || undefined}
        onChange={(e) => {
          onChange(e.target.value)
          setDone(false)
        }}
        onBlur={() => setDone(true)}
        onKeyDown={(e) => e.key === 'Enter' && setDone(true)}
        {...input}
      />
    </Field>
  )
}

const kinds = {
  whole: { keys: 'numeric', clean: (text: string) => text.replace(/\D/g, '') },
  decimal: { keys: 'decimal', clean: (text: string) => text.replace(',', '.').replace(/[^\d.]/g, '') },
  word: { keys: 'text', clean: (text: string) => text },
} as const

/** A number in a dialog, with what it is in inside the field. What is wrong with it shows as it is typed. */
export function NumberField({
  label,
  value,
  onChange,
  check,
  unit,
  placeholder,
  hint,
  kind = 'whole',
}: {
  label: string
  value: string
  onChange: (text: string) => void
  check?: Check
  unit?: string
  placeholder?: string
  hint?: ReactNode
  /** What it takes: digits, a fraction too, or also a word that stands for a number. */
  kind?: keyof typeof kinds
}) {
  const id = useId()
  const wrong = check?.(value)
  return (
    <Field label={label} htmlFor={id} hint={hint} error={wrong}>
      <span className="relative block">
        <Input
          id={id}
          inputMode={kinds[kind].keys}
          autoComplete="off"
          placeholder={placeholder}
          value={value}
          aria-invalid={!!wrong || undefined}
          className={unit && 'pr-14!'}
          onChange={(e) => onChange(kinds[kind].clean(e.target.value))}
        />
        {unit && <span className="pointer-events-none absolute inset-y-0 right-3.5 flex items-center text-body text-fg-subtle">{unit}</span>}
      </span>
    </Field>
  )
}

/** Something in a dialog that is on or off, and what that does. */
export function SwitchField({ label, hint, checked, onChange }: { label: string; hint?: ReactNode; checked: boolean; onChange: (on: boolean) => void }) {
  return (
    <div className="flex items-start justify-between gap-6">
      <span className="min-w-0">
        <span className="block text-body font-medium">{label}</span>
        {hint && <span className="mt-1 block text-caption text-fg-muted">{hint}</span>}
      </span>
      <Switch label={label} checked={checked} onChange={onChange} />
    </div>
  )
}
