import { useEffect, useRef, type ReactNode, type Ref } from 'react'
import { Code } from '@/components/code/Code'
import { cn } from '@/lib/cn'
import { editKeys } from './editing'

/**
 * The file as a field: a textarea whose text is clear, over a coloured copy of it. Both lie in one
 * box that scrolls, so they never part, and the caret, the selection and undo are the browser's own.
 */
export function FileEditor({
  ref,
  value,
  onChange,
  onLeave,
  onSubmit,
  problemLine,
  children,
}: {
  ref?: Ref<HTMLTextAreaElement>
  value: string
  /** `whole` when the text was pasted or dropped, not typed. */
  onChange: (v: string, whole: boolean) => void
  onLeave: () => void
  onSubmit: () => void
  /** The line something is wrong on: it is marked, and comes into view when the file is a new one. */
  problemLine?: number
  /** What stands under the first line while the file is empty. */
  children?: ReactNode
}) {
  /** The text as it was last typed: whoever types keeps their place. */
  const typed = useRef<string>(undefined)
  const mark = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (problemLine && typed.current !== value) mark.current?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
    // Only when the problem is another one, not with each letter.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [problemLine])
  return (
    <div
      className={cn(
        'grid flex-1 font-mono text-caption leading-(--line) [--line:20px] pointer-coarse:text-subtitle pointer-coarse:[--line:24px]',
        // On a phone the page scrolls the file, as long as it is; only long lines move by themselves.
        'max-md:flex-[1_0_auto] max-md:overflow-x-auto max-md:overflow-y-hidden max-md:overscroll-x-contain md:min-h-0 md:overflow-auto md:overscroll-contain',
      )}
    >
      <div className="relative grid min-h-full w-max min-w-full">
        {problemLine && (
          <div
            ref={mark}
            aria-hidden
            className="pointer-events-none absolute inset-x-0 h-(--line) scroll-my-24 bg-danger-soft max-md:scroll-mb-(--foot)"
            style={{ top: `calc(1rem + ${problemLine - 1} * var(--line))` }}
          />
        )}
        <pre aria-hidden className="pointer-events-none relative col-start-1 row-start-1 m-0 px-5 py-4 font-[inherit] whitespace-pre text-fg">
          <Code lang="yaml">{value}</Code>
          {'\n'}
        </pre>
        <textarea
          ref={ref}
          aria-label="Compose file"
          aria-invalid={!!problemLine}
          spellCheck={false}
          autoCapitalize="off"
          autoComplete="off"
          autoCorrect="off"
          wrap="off"
          placeholder="Paste a Compose file, or a link to one"
          value={value}
          onChange={(e) => {
            const whole = /^insertFrom/.test((e.nativeEvent as InputEvent).inputType ?? '')
            typed.current = whole ? undefined : e.target.value
            onChange(e.target.value, whole)
          }}
          onKeyDown={(e) => editKeys(e, onLeave, onSubmit)}
          className="relative col-start-1 row-start-1 h-full w-full resize-none overflow-hidden bg-transparent px-5 py-4 whitespace-pre text-transparent caret-fg outline-none placeholder:font-sans placeholder:text-body placeholder:text-fg-muted pointer-coarse:placeholder:text-subtitle"
        />
        {children}
      </div>
    </div>
  )
}
