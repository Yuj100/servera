import { useMutation } from '@tanstack/react-query'
import { useRef, useState, type InputHTMLAttributes, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { Field, Input } from '@/components/ui/Input'
import { cn } from '@/lib/cn'
import { troubleOf, type Trouble } from './words'

interface DoorField extends InputHTMLAttributes<HTMLInputElement> {
  name: NonNullable<Trouble['field']>
  label: string
  hint?: string
  /** What is wrong with what stands there, before it is sent. */
  check?: (value: string) => string | undefined
}

/**
 * The one form of the entrance: its fields, and one button. What is wrong stands under the field it is
 * about, which takes the focus, and goes when it is changed. The fields keep their own values, which are
 * read when the form is sent, so a password manager fills them as it likes.
 */
export function DoorForm({
  fields,
  button,
  send,
  explain = troubleOf,
  trouble: from,
  children,
}: {
  fields: DoorField[]
  button: string
  send: (values: Record<string, string>) => Promise<unknown>
  /** The server's answer in words; undefined when it was dealt with elsewhere. */
  explain?: (err: unknown) => Trouble | undefined | Promise<Trouble | undefined>
  /** What is wrong before anything was sent. */
  trouble?: Trouble
  children?: ReactNode
}) {
  const form = useRef<HTMLFormElement>(null)
  const [troubles, setTroubles] = useState<Trouble[]>(from ? [from] : [])
  const at = (name?: string) => troubles.find((t) => t.field === name || (!name && !fields.some((f) => f.name === t.field)))?.text
  const show = (list: Trouble[]) => {
    setTroubles(list)
    const first = fields.find((f) => list.some((t) => t.field === f.name))
    if (first) form.current?.querySelector<HTMLInputElement>(`[name="${first.name}"]`)?.focus()
  }
  const sending = useMutation({
    mutationFn: send,
    // The form shows a failure itself.
    meta: { silent: true },
    onError: async (err) => {
      const t = await explain(err)
      if (t) show([t])
    },
  })
  return (
    <form
      ref={form}
      noValidate
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        if (sending.isPending) return
        const values = Object.fromEntries([...new FormData(e.currentTarget)].map(([k, v]) => [k, String(v)]))
        const wrong = fields.flatMap(({ name, check }) => {
          const text = check?.(values[name] ?? '')
          return text ? [{ field: name, text }] : []
        })
        show(wrong)
        if (!wrong.length) sending.mutate(values)
      }}
    >
      {fields.map(({ label, hint, check: _, ...input }, i) => {
        const id = `door-${input.name}`
        const text = at(input.name)
        const props = {
          ...input,
          id,
          enterKeyHint: i === fields.length - 1 ? ('go' as const) : ('next' as const),
          'aria-invalid': text ? true : undefined,
          'aria-describedby': text ? `${id}-error` : undefined,
          onChange: () => setTroubles((all) => all.filter((t) => t.field && t.field !== input.name)),
        }
        return (
          // One field alone has been named by the title of the page.
          <Field key={input.name} label={fields.length > 1 ? label : <span className="sr-only">{label}</span>} htmlFor={id} hint={hint} error={text}>
            {input.type === 'password' ? <PasswordInput {...props} /> : <Input {...props} />}
          </Field>
        )
      })}
      {children}
      <div className="mt-2 flex flex-col gap-3">
        <Button type="submit" variant="primary" size="lg" className="w-full" loading={sending.isPending}>
          {button}
        </Button>
        {at() && (
          <p role="alert" className="text-center text-caption text-balance text-danger">
            {at()}
          </p>
        )}
      </div>
    </form>
  )
}

/** A password, which can be read while it is typed: there is no second field to type it in again. */
function PasswordInput({ className, onChange, ...rest }: InputHTMLAttributes<HTMLInputElement>) {
  const [shown, setShown] = useState(false)
  const [filled, setFilled] = useState(false)
  return (
    <div className="relative">
      <Input
        {...rest}
        type={shown ? 'text' : 'password'}
        autoCapitalize="none"
        autoCorrect="off"
        spellCheck={false}
        className={cn(filled && 'pr-16', className)}
        onChange={(e) => {
          setFilled(e.target.value !== '')
          onChange?.(e)
        }}
      />
      {filled && (
        <button
          type="button"
          aria-pressed={shown}
          aria-label="Show password"
          // The caret stays where it is.
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => setShown(!shown)}
          className="absolute inset-y-1 right-1 animate-fade-in rounded-xs px-2.5 text-caption font-medium text-fg-muted transition-colors hover:text-fg"
        >
          {shown ? 'Hide' : 'Show'}
        </button>
      )}
    </div>
  )
}
