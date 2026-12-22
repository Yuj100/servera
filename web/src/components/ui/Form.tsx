import { useState, type ComponentProps, type ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { Asked, useWants } from './wants'

/**
 * A form whose button can always be pressed (experience.md). What is still missing says so at its own
 * place and gets the keyboard, the first of them only; until then nothing is sent. A field says what it
 * wants with `wants` (Field), anything else with Wanted.
 */
export function Form({ onSend, onChange, ...rest }: Omit<ComponentProps<'form'>, 'onSubmit' | 'noValidate'> & { onSend: () => unknown }) {
  const [asked, setAsked] = useState<string>()
  return (
    <Asked value={asked}>
      <form
        noValidate
        {...rest}
        onChange={(e) => {
          setAsked(undefined)
          onChange?.(e)
        }}
        onSubmit={(e) => {
          e.preventDefault()
          // React carries the event to a form around the dialog's trigger.
          e.stopPropagation()
          const first = e.currentTarget.querySelector<HTMLElement>('[data-wants]')
          setAsked(first?.dataset.wants)
          if (!first) return void onSend()
          // Of two fields side by side, the empty one.
          const fields = [...first.querySelectorAll<HTMLElement>('input:not([type=hidden]):not([disabled]), textarea, select, button:not([disabled])')]
          const at = fields.find((f) => f instanceof HTMLInputElement && !f.value) ?? fields[0]
          at?.focus()
        }}
      />
    </Asked>
  )
}

/** Something in a form that is not a field, and what it wants under it once the button was pressed. */
export function Wanted({ wants, className, children }: { wants: string | false | undefined; className?: string; children?: ReactNode }) {
  const { at, said } = useWants(wants)
  return (
    <div {...at}>
      {children}
      {said && (
        <p role="alert" className={cn('text-caption text-danger', !!children && 'mt-2', className)}>
          {said}
        </p>
      )}
    </div>
  )
}
