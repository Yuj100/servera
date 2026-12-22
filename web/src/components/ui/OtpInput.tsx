import { useState } from 'react'
import { cn } from '@/lib/cn'
import { otpCode } from './otpCode'

/**
 * A short code as slots in two halves. One real input lies over them, so typing, pasting the whole
 * code, the phone's and the browser's code autofill, and screen readers all work as with a field;
 * the slots only draw it. onComplete runs when the last one is in.
 */
export function OtpInput({
  id,
  value,
  onChange,
  onComplete,
  invalid,
  busy,
  disabled,
  autoFocus,
  length = 6,
  letters = false,
  label = 'Code',
  describedBy,
}: {
  id?: string
  value: string
  onChange: (code: string) => void
  onComplete?: (code: string) => void
  /** The last code was refused: the slots are drawn in red until it changes, and it can be typed over. */
  invalid?: boolean
  /** The code is on its way: it stays, and cannot be changed. */
  busy?: boolean
  disabled?: boolean
  autoFocus?: boolean
  length?: number
  /** Letters and digits, in capitals, as a terminal shows them; otherwise digits only. */
  letters?: boolean
  label?: string
  /** The element that says what is wrong with the code. */
  describedBy?: string
}) {
  const [focused, setFocused] = useState(false)
  const code = otpCode(value, { length, letters })
  const active = Math.min(code.length, length - 1)
  const half = Math.ceil(length / 2)

  const slot = (i: number) => {
    const on = focused && i === active && !disabled && !busy
    return (
      <div
        key={i}
        className={cn(
          'relative flex h-12 min-w-0 flex-1 items-center justify-center rounded-control bg-[var(--field)] font-mono text-title text-fg transition-[box-shadow,color] duration-press',
          invalid ? 'shadow-[inset_0_0_0_1.5px_var(--danger)]' : on && 'shadow-[inset_0_0_0_1.5px_var(--fg)]',
          busy && 'animate-pulse text-fg-muted',
          disabled && 'opacity-60',
        )}
      >
        {code[i] && (
          <span key={code[i]} className="animate-label-in">
            {code[i]}
          </span>
        )}
        {on && code.length < length && <span aria-hidden className="absolute h-5 w-px animate-caret bg-fg" />}
      </div>
    )
  }

  return (
    <div className="relative">
      <input
        id={id}
        aria-label={label}
        aria-invalid={invalid || undefined}
        aria-describedby={invalid ? describedBy : undefined}
        aria-busy={busy || undefined}
        value={code}
        disabled={disabled}
        readOnly={busy}
        autoFocus={autoFocus}
        inputMode={letters ? 'text' : 'numeric'}
        autoComplete={letters ? 'off' : 'one-time-code'}
        autoCapitalize={letters ? 'characters' : 'none'}
        autoCorrect="off"
        pattern={letters ? undefined : '[0-9]*'}
        spellCheck={false}
        onFocus={() => setFocused(true)}
        onBlur={() => setFocused(false)}
        onChange={(e) => {
          const next = otpCode(e.target.value, { length, letters, refused: invalid })
          onChange(next)
          if (next.length === length && next !== code) onComplete?.(next)
        }}
        // Over the slots, invisible: clicks, the caret's keys and selection go to it.
        className="absolute inset-0 z-10 size-full cursor-text bg-transparent text-transparent caret-transparent opacity-0 outline-none"
      />
      <div aria-hidden className={cn('flex items-center', length > 6 ? 'gap-1.5' : 'gap-2')}>
        {Array.from({ length: half }, (_, i) => slot(i))}
        <span className="w-2 shrink-0 text-center text-fg-subtle">{letters ? '–' : '·'}</span>
        {Array.from({ length: length - half }, (_, i) => slot(half + i))}
      </div>
    </div>
  )
}
