import { useRef, useState } from 'react'
import { cn } from '@/lib/cn'

/**
 * A one-time code as six slots, three and three. One real input lies over them, so typing, pasting
 * the whole code, the phone's and the browser's code autofill, and screen readers all work as with
 * a field; the slots only draw it. The code is digits only; onComplete runs when the last one is in.
 */
export function OtpInput({
  id,
  value,
  onChange,
  onComplete,
  invalid,
  disabled,
  autoFocus,
  length = 6,
  label = 'Code',
}: {
  id?: string
  value: string
  onChange: (code: string) => void
  onComplete?: (code: string) => void
  /** The last code was refused: the slots are drawn in red until it changes. */
  invalid?: boolean
  disabled?: boolean
  autoFocus?: boolean
  length?: number
  label?: string
}) {
  const ref = useRef<HTMLInputElement>(null)
  const [focused, setFocused] = useState(false)
  const digits = value.replace(/\D/g, '').slice(0, length)
  const active = Math.min(digits.length, length - 1)
  const half = Math.ceil(length / 2)

  const slot = (i: number) => {
    const on = focused && i === active && !disabled
    return (
      <div
        key={i}
        className={cn(
          'relative flex h-12 flex-1 items-center justify-center rounded-control bg-[var(--field)] font-mono text-title text-fg transition-shadow duration-press',
          invalid
            ? 'shadow-[inset_0_0_0_1.5px_var(--danger)]'
            : on
              ? 'shadow-[inset_0_0_0_1.5px_var(--fg),0_0_0_4px_color-mix(in_srgb,var(--fg)_10%,transparent)]'
              : 'shadow-[inset_0_0_0_1px_var(--border-strong)]',
          disabled && 'opacity-60',
        )}
      >
        {digits[i] ?? ''}
        {on && digits.length < length && <span aria-hidden className="absolute h-5 w-px animate-caret bg-fg" />}
      </div>
    )
  }

  return (
    <div className="relative">
      <input
        ref={ref}
        id={id}
        aria-label={label}
        aria-invalid={invalid || undefined}
        value={digits}
        disabled={disabled}
        autoFocus={autoFocus}
        inputMode="numeric"
        autoComplete="one-time-code"
        pattern="[0-9]*"
        maxLength={length}
        spellCheck={false}
        onFocus={() => setFocused(true)}
        onBlur={() => setFocused(false)}
        onChange={(e) => {
          const next = e.target.value.replace(/\D/g, '').slice(0, length)
          onChange(next)
          if (next.length === length && next !== digits) onComplete?.(next)
        }}
        // Over the slots, invisible: clicks, the caret's keys and selection go to it.
        className="absolute inset-0 z-10 size-full cursor-text bg-transparent text-transparent caret-transparent opacity-0 outline-none"
      />
      <div aria-hidden className="flex items-center gap-2">
        {Array.from({ length: half }, (_, i) => slot(i))}
        <span className="w-2 shrink-0 text-center text-fg-subtle">·</span>
        {Array.from({ length: length - half }, (_, i) => slot(half + i))}
      </div>
    </div>
  )
}
