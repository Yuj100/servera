import { forwardRef, useRef, type TextareaHTMLAttributes } from 'react'
import { useLine } from '@/components/ui/line'
import { cn } from '@/lib/cn'
import type { Lang } from '@/lib/syntax'
import { Code } from './Code'
import { useFollowsEnd } from './useFollowsEnd'

type Area = Omit<TextareaHTMLAttributes<HTMLTextAreaElement>, 'value' | 'rows' | 'wrap'> & { lang: Lang; value: string }

/**
 * A textarea whose text is clear, over a coloured copy of it. The copy gives the height, so the field
 * grows with its text; both lie in one box that scrolls, so they never part. The caret, the selection,
 * undo and what a phone's keyboard does stay the browser's own.
 */
export const CodeArea = forwardRef<HTMLTextAreaElement, Area & { /** The box: its place, its height, its ground. */ box?: string; /** One line, that moves sideways. */ line?: boolean }>(function CodeArea(
  { lang, value, box, line, className, placeholder, onChange, ...rest },
  ref,
) {
  const around = useRef<HTMLDivElement>(null)
  useFollowsEnd(around, value)
  const text = cn(
    'text-left font-mono leading-5! pointer-coarse:text-subtitle!',
    line ? 'whitespace-pre' : 'wrap-anywhere whitespace-pre-wrap',
    className,
  )
  return (
    <div ref={around} className={cn(line ? '[scrollbar-width:none] overflow-x-auto overflow-y-hidden' : 'overflow-y-auto', 'flex flex-col overscroll-contain', box)}>
      <div className={cn('relative shrink-0 grow', line && 'w-max min-w-full')}>
        <div aria-hidden className={cn(text, 'text-fg')}>
          {value ? <Code lang={lang}>{value}</Code> : <span className="invisible font-sans">{placeholder}</span>}
          {'\u200b'}
        </div>
        <textarea
          ref={ref}
          rows={1}
          wrap={line ? 'off' : undefined}
          spellCheck={false}
          autoComplete="off"
          autoCapitalize="none"
          autoCorrect="off"
          value={value}
          placeholder={placeholder}
          onChange={(e) => {
            // What is dropped into one line stays one.
            if (line && e.target.value.includes('\n')) e.target.value = e.target.value.replace(/\s*\n\s*/g, ' ')
            onChange?.(e)
          }}
          onPaste={(e) => {
            // As typed text, which keeps the caret and undo.
            const pasted = line ? e.clipboardData.getData('text/plain') : ''
            if (!pasted.includes('\n')) return
            e.preventDefault()
            document.execCommand('insertText', false, pasted.trim().replace(/\s*\n\s*/g, ' '))
          }}
          {...rest}
          className={cn(text, 'absolute inset-0 block size-full resize-none overflow-hidden bg-transparent text-transparent caret-fg outline-none placeholder:font-sans placeholder:text-fg-subtle focus-visible:outline-none')}
        />
      </div>
    </div>
  )
})

/** The same as a field of a form, with the look of the others (ui/Input). */
export const CodeField = forwardRef<HTMLTextAreaElement, Area & { box?: string; small?: boolean }>(function CodeField({ box, small, className, ...rest }, ref) {
  const line = useLine(rest)
  return (
    <CodeArea
      ref={ref}
      aria-describedby={line['aria-describedby']}
      {...rest}
      aria-invalid={line['aria-invalid']}
      className={cn('px-3.5 py-2.5', small ? 'text-caption' : 'text-body', className)}
      box={cn(
        'w-full rounded-control bg-[var(--field)] transition-[box-shadow,background-color] focus-within:bg-bg has-disabled:opacity-60',
        line['aria-invalid'] ? 'shadow-[inset_0_0_0_1.5px_var(--danger)]' : 'focus-within:shadow-[inset_0_0_0_1.5px_var(--fg)]',
        box,
      )}
    />
  )
})
