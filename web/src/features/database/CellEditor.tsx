import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { MenuChoice, MenuChoices, MenuContent, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { cn } from '@/lib/cn'
import { isApply } from './held'

/** Ends a change: with a value, or undefined to leave the cell as it was; then where to go. */
export type Finish = (value: string | null | undefined, then?: 'next' | 'previous' | 'left') => void

/**
 * A cell being changed, in its own place. Enter keeps the value, Escape leaves it, Tab goes on to the
 * next one; a column with a few values to choose from offers them.
 */
export function CellEditor({
  value,
  blank,
  text,
  end,
  flip,
  choices,
  nullable,
  finish,
  onClosed,
}: {
  value: string | null
  /** What stands there when nothing is typed: "NULL", "required". */
  blank?: string
  /** What was typed over the cell, in place of its value. */
  text?: string
  end?: boolean
  /** Grows to the left: the cell stands at the end of the window. */
  flip?: boolean
  choices?: string[]
  nullable: boolean
  finish: Finish
  /** A menu of choices gives the keyboard back only once it is gone. */
  onClosed: () => void
}) {
  const [draft, setDraft] = useState(text ?? value ?? '')
  const field = useRef<HTMLTextAreaElement>(null)
  // A value that is kept or left ends the change once: what follows (losing focus) is not another.
  const done = useRef(false)
  const end_ = (v: string | null | undefined, then?: Parameters<Finish>[1]) => {
    if (done.current) return
    done.current = true
    finish(v, then)
  }

  useLayoutEffect(() => {
    const el = field.current
    if (!el) return
    el.focus({ preventScroll: true })
    if (text === undefined) el.select()
    else el.setSelectionRange(el.value.length, el.value.length)
  }, [text])
  useLayoutEffect(() => {
    const el = field.current
    if (!el) return
    el.style.height = '0'
    el.style.height = `${Math.min(el.scrollHeight, 240)}px`
  }, [draft])

  if (choices) {
    return (
      <>
        <span className="absolute inset-0 rounded-xs shadow-[inset_0_0_0_1.5px_var(--change)]" />
        {value}
        <Choices value={value} choices={choices} nullable={nullable} end={end} onDone={end_} onClosed={onClosed} />
      </>
    )
  }

  const long = draft.length > 24
  return (
    <textarea
      ref={field}
      aria-label="New value"
      rows={1}
      spellCheck={false}
      autoComplete="off"
      placeholder={text === undefined ? blank : undefined}
      value={draft}
      onChange={(e) => setDraft(e.target.value)}
      onBlur={() => end_(draft === (value ?? '') ? undefined : draft, 'left')}
      onKeyDown={(e) => {
        const kept = draft === (value ?? '') ? undefined : draft
        // The press goes on to what applies the changes, this one among them.
        if (isApply(e)) return end_(kept)
        e.stopPropagation()
        if (e.nativeEvent.isComposing) return
        if (e.key === 'Escape') end_(undefined)
        else if (e.key === 'Enter' && !e.shiftKey) end_(kept)
        else if (e.key === 'Tab') end_(kept, e.shiftKey ? 'previous' : 'next')
        else return
        e.preventDefault()
      }}
      className={cn(
        'absolute -top-px z-10 block min-h-[37px] resize-none overflow-y-auto rounded-xs bg-bg px-3 py-2 font-mono text-caption leading-[20px] text-fg shadow-[inset_0_0_0_1.5px_var(--change),var(--shadow-md)] outline-none select-text placeholder:font-sans placeholder:text-micro placeholder:text-fg-subtle placeholder:italic focus-visible:outline-none',
        end && !long && 'text-right',
        flip ? 'right-0' : 'left-0',
      )}
      style={{ width: long ? 'max(100%, 480px)' : '100%' }}
    />
  )
}

/** The values a column takes, to choose one from. */
export function Choices({
  value,
  choices,
  nullable,
  end,
  onDone,
  onClosed,
}: {
  value: string | null
  choices: string[]
  nullable: boolean
  end?: boolean
  onDone: (v: string | null | undefined) => void
  onClosed: () => void
}) {
  const now = useRef<HTMLSpanElement>(null)
  // The menu takes the focus as it opens; then it stands on the value there is, as a select does.
  useEffect(() => {
    const soon = requestAnimationFrame(() => now.current?.closest<HTMLElement>('[role=menuitemradio]')?.focus())
    return () => cancelAnimationFrame(soon)
  }, [])
  const options = [...choices.map((c) => ({ value: c as string | null, label: c || 'empty' })), ...(nullable ? [{ value: null, label: 'NULL' }] : [])]
  return (
    <MenuRoot open onOpenChange={(o) => !o && onDone(undefined)}>
      <MenuTrigger asChild>
        <span className="absolute inset-0" />
      </MenuTrigger>
      <MenuContent
        align={end ? 'end' : 'start'}
        className="max-h-80 overflow-y-auto"
        onCloseAutoFocus={(e) => {
          e.preventDefault()
          onClosed()
        }}
      >
        <MenuChoices value={String(options.findIndex((o) => o.value === value))} onChange={(i) => onDone(options[Number(i)].value)}>
          {options.map((o, i) => (
            <MenuChoice key={i} value={String(i)}>
              <span ref={o.value === value ? now : undefined} className={o.value ? 'font-mono text-caption' : 'text-fg-muted italic'}>
                {o.label}
              </span>
            </MenuChoice>
          ))}
        </MenuChoices>
      </MenuContent>
    </MenuRoot>
  )
}
