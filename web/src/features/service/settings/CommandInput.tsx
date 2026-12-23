import { forwardRef, type ComponentProps } from 'react'
import { CodeField } from '@/components/code/CodeField'
import { cn } from '@/lib/cn'
import type { Lang } from '@/lib/syntax'

/**
 * A field for a command, which is often longer than a field is wide: it wraps, and the field grows with
 * it. With `lines` it holds a text of several, and Enter begins one.
 */
export const CommandInput = forwardRef<HTMLTextAreaElement, Omit<ComponentProps<typeof CodeField>, 'lang' | 'ref'> & { lang?: Lang; lines?: boolean }>(function CommandInput({ lang = 'shell', box, lines, onKeyDown, ...rest }, ref) {
  return (
    <CodeField
      ref={ref}
      lang={lang}
      box={cn('max-h-95 min-h-10', box)}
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
