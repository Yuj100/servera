import { forwardRef, type TextareaHTMLAttributes } from 'react'
import { Textarea } from '@/components/ui/Input'
import { cn } from '@/lib/cn'

/**
 * A field for a command, which is often longer than a field is wide: it wraps, and the field grows with
 * it. With `lines` it holds a text of several, and Enter begins one.
 */
export const CommandInput = forwardRef<HTMLTextAreaElement, TextareaHTMLAttributes<HTMLTextAreaElement> & { lines?: boolean }>(function CommandInput({ className, lines, onKeyDown, ...rest }, ref) {
  return (
    <Textarea
      ref={ref}
      rows={1}
      spellCheck={false}
      autoComplete="off"
      autoCapitalize="none"
      className={cn('block max-h-95 min-h-10 resize-none leading-5! wrap-anywhere [field-sizing:content]', className)}
      onKeyDown={(e) => {
        onKeyDown?.(e)
        // Enter saves, as in any field; a command of several lines is pasted, or typed with Shift.
        if (!lines && e.key === 'Enter' && !e.shiftKey && !e.defaultPrevented) {
          e.preventDefault()
          e.currentTarget.form?.requestSubmit()
        }
      }}
      {...rest}
    />
  )
})
