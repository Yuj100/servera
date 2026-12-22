import { createContext, forwardRef, useContext, type AriaAttributes, type InputHTMLAttributes, type ReactNode, type SelectHTMLAttributes, type TextareaHTMLAttributes } from 'react'
import { cn } from '@/lib/cn'
import { useWants } from './wants'

const field =
  'w-full rounded-control border-0 bg-[var(--field)] px-3.5 text-body text-fg placeholder:text-fg-subtle ' +
  'transition-[box-shadow,background-color] focus:outline-none focus-visible:outline-none ' +
  'focus:bg-bg focus:shadow-[inset_0_0_0_1.5px_var(--fg)] disabled:opacity-60 ' +
  'aria-[invalid=true]:shadow-[inset_0_0_0_1.5px_var(--danger)] ' +
  // Browsers paint what they filled in themselves in a colour of their own: it keeps the field's.
  'autofill:shadow-[inset_0_0_0_40px_var(--field)] autofill:[-webkit-text-fill-color:var(--fg)] autofill:caret-fg ' +
  'autofill:focus:shadow-[inset_0_0_0_1.5px_var(--fg),inset_0_0_0_40px_var(--bg)] ' +
  'autofill:aria-[invalid=true]:shadow-[inset_0_0_0_1.5px_var(--danger),inset_0_0_0_40px_var(--field)]'

/** The line under a field, by the field it is about: read out with it. */
const Line = createContext<{ of: string; id: string; wrong: boolean } | undefined>(undefined)
function useLine(rest: { id?: string; 'aria-invalid'?: AriaAttributes['aria-invalid'] }) {
  const line = useContext(Line)
  const mine = line && line.of === rest.id ? line : undefined
  return { 'aria-describedby': mine?.id, 'aria-invalid': rest['aria-invalid'] || mine?.wrong || undefined }
}

export const Input = forwardRef<HTMLInputElement, InputHTMLAttributes<HTMLInputElement>>(function Input(
  { className, ...rest },
  ref,
) {
  const line = useLine(rest)
  // Browsers set the text of an input a pixel low: this puts it on the line of a label beside it.
  return <input ref={ref} className={cn(field, 'h-10 pb-px', className)} aria-describedby={line['aria-describedby']} {...rest} aria-invalid={line['aria-invalid']} />
})

export const Textarea = forwardRef<HTMLTextAreaElement, TextareaHTMLAttributes<HTMLTextAreaElement>>(
  function Textarea({ className, ...rest }, ref) {
    const line = useLine(rest)
    return <textarea ref={ref} className={cn(field, 'py-2.5 leading-relaxed', className)} aria-describedby={line['aria-describedby']} {...rest} aria-invalid={line['aria-invalid']} />
  },
)

export const Select = forwardRef<HTMLSelectElement, SelectHTMLAttributes<HTMLSelectElement>>(function Select(
  { className, children, ...rest },
  ref,
) {
  const line = useLine(rest)
  return (
    <select ref={ref} className={cn(field, 'h-10 appearance-none bg-no-repeat pr-8', 'select-chevron', className)} aria-describedby={line['aria-describedby']} {...rest} aria-invalid={line['aria-invalid']}>
      {children}
    </select>
  )
})

export function Field({
  label,
  htmlFor,
  hint,
  error: given,
  wants,
  children,
  className,
}: {
  label: ReactNode
  htmlFor?: string
  hint?: ReactNode
  error?: ReactNode
  /** What it still wants, said when the form's button is pressed (Form.tsx). */
  wants?: string | false
  children: ReactNode
  className?: string
}) {
  const { at, said } = useWants(wants)
  const error = given || said
  const line = htmlFor && (error || hint) ? `${htmlFor}-${error ? 'error' : 'hint'}` : undefined
  return (
    <div {...at} className={cn('flex flex-col gap-2', className)}>
      <label htmlFor={htmlFor} className="text-body font-medium text-fg">
        {label}
      </label>
      <Line value={line && htmlFor ? { of: htmlFor, id: line, wrong: !!error } : undefined}>{children}</Line>
      {error ? (
        <p id={line} className="text-caption text-danger" role="alert">
          {error}
        </p>
      ) : hint ? (
        <p id={line} className="text-caption text-fg-subtle">
          {hint}
        </p>
      ) : null}
    </div>
  )
}

export function Switch({
  checked,
  onChange,
  label,
  id,
  disabled,
}: {
  checked: boolean
  onChange: (v: boolean) => void
  label: string
  id?: string
  disabled?: boolean
}) {
  return (
    <button
      id={id}
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className={cn(
        'touch inline-flex h-[26px] w-[44px] shrink-0 items-center rounded-full transition-colors duration-surface disabled:opacity-50',
        checked ? 'bg-accent' : 'bg-surface-3',
      )}
    >
      <span
        className={cn(
          'inline-block size-[22px] rounded-full shadow-[0_1px_3px_rgb(0_0_0/0.25)] transition-[translate,background-color] duration-surface',
          checked ? 'translate-x-5 bg-accent-fg' : 'translate-x-0.5 bg-white',
        )}
      />
    </button>
  )
}
