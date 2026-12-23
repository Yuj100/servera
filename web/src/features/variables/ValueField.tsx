import * as RP from '@radix-ui/react-popover'
import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type FocusEvent, type KeyboardEvent, type ReactNode, type Ref } from 'react'
import { Braces } from 'lucide-react'
import { Part, Reference } from '@/components/code/Code'
import { useFollowsEnd } from '@/components/code/useFollowsEnd'
import { IconButton } from '@/components/ui/IconButton'
import { cn } from '@/lib/cn'
import { insertReference, missing, rankCandidates, referenceAtCaret, referenceCandidates, splitReferences, type Candidate } from '@/lib/references'
import { placed, type Lang } from '@/lib/syntax'
import type { References } from '@/lib/types'
import { ReferenceMark } from './ReferenceMark'
import { usePressed } from './usePressed'

/** Text and what is drawn under it share every measure, so that one stands exactly on the other. */
const line = 'px-3 py-2 font-mono text-caption leading-5 break-all whitespace-pre-wrap pointer-coarse:text-subtitle'

/**
 * The field for a value. It grows with its text, and it knows references: `$` opens the variables a
 * value can lead to, the likeliest first, matched as one types. Arrows move, Enter or Tab takes one,
 * Escape closes the list. Without `lines` Enter is the caller's, and Shift with it starts a new line.
 */
export function ValueField({
  value,
  onChange,
  refs,
  selfId,
  name,
  label,
  placeholder,
  lines = false,
  lang = 'value',
  invalid,
  replace,
  onReplaced,
  onEnter,
  onEscape,
  onLeave,
  className,
  ref,
}: {
  value: string
  onChange: (value: string) => void
  refs: References | undefined
  /** The service the value belongs to, none for a shared one. */
  selfId?: string
  /** The variable's name: what suits it is offered first, and never the variable itself. */
  name?: string
  label: string
  placeholder?: string
  /** A text of many lines, as high as its page lets it be. */
  lines?: boolean
  lang?: Lang
  invalid?: boolean
  /** Opens with the list, to put another reference in the place of the one that stands there; typing looks for it. */
  replace?: [number, number]
  /** Another one was taken, and that was all there was to do here. */
  onReplaced?: (value: string) => void
  onEnter?: () => void
  onEscape?: () => void
  /** The focus went elsewhere on the page: to what took it, or to what is pressed. */
  onLeave?: (to: Element | null) => void
  className?: string
  ref?: Ref<HTMLTextAreaElement>
}) {
  const box = useRef<HTMLDivElement>(null)
  const area = useRef<HTMLTextAreaElement>(null)
  const mark = useRef<HTMLSpanElement>(null)
  const list = useId()
  const [caret, setCaret] = useState<number | null>(null)
  const [focused, setFocused] = useState(false)
  const [closed, setClosed] = useState<number | null>(null) // where the reference stands whose list Escape closed
  const [active, setActive] = useState(0)
  const [replacing, setReplacing] = useState(replace ?? null)
  const nextCaret = useRef<number | null>(null)

  const typing = replacing ? { start: replacing[0], end: replacing[1], query: '' } : caret === null ? null : referenceAtCaret(value, caret)
  const candidates = useMemo(() => (refs ? referenceCandidates(refs, selfId, name) : []), [refs, selfId, name])
  const query = typing?.query
  const matches = useMemo(() => (query === undefined ? [] : rankCandidates(query, candidates, name)), [query, candidates, name])
  const offers = !lines && candidates.length > 0
  const open = focused && !!typing && closed !== typing.start && matches.length > 0
  const current = Math.min(active, matches.length - 1)

  useFollowsEnd(box, value)

  // React wrote the new value; the caret stands behind what was put in.
  useLayoutEffect(() => {
    if (nextCaret.current === null) return
    area.current?.setSelectionRange(nextCaret.current, nextCaret.current)
    setCaret(nextCaret.current)
    nextCaret.current = null
  }, [value])

  // A finger has no `$` at hand: a button at the end of the field opens the same list, where the caret is.
  const offer = () => {
    const at = area.current?.selectionStart ?? value.length
    area.current?.focus()
    setClosed(null)
    setActive(0)
    setReplacing([at, at])
  }

  const take = (c: Candidate) => {
    if (!typing) return
    const r = insertReference(value, typing.start, typing.end, c.path)
    setActive(0)
    if (replace && onReplaced) return onReplaced(r.text)
    nextCaret.current = r.caret
    onChange(r.text)
  }

  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.nativeEvent.isComposing) return
    if (open) {
      const step = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0
      if (step) {
        e.preventDefault()
        return setActive((current + step + matches.length) % matches.length)
      }
      if (e.key === 'Enter' || (e.key === 'Tab' && !e.shiftKey)) {
        e.preventDefault()
        return take(matches[current])
      }
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        setClosed(typing!.start)
        return setReplacing(null)
      }
    }
    if (e.key === 'Escape' && onEscape) {
      e.preventDefault()
      e.stopPropagation()
      return onEscape()
    }
    if (e.key === 'Enter' && !lines && !e.shiftKey) {
      e.preventDefault()
      onEnter?.()
    }
  }

  const pressed = usePressed()
  const onBlur = (e: FocusEvent<HTMLTextAreaElement>) => {
    setFocused(false)
    // Another window took the focus, not another part of this one.
    if (document.activeElement === e.currentTarget) return
    const to = e.relatedTarget ?? pressed.what()
    if (onLeave) pressed.after(() => onLeave(to))
  }

  return (
    <RP.Root open={open}>
      <RP.Anchor virtualRef={lines ? mark : box} />
      <div
        ref={box}
        className={cn(
          'relative rounded-control bg-[var(--field)] transition-[background-color,box-shadow]',
          'focus-within:bg-bg',
          invalid ? 'shadow-[inset_0_0_0_1.5px_var(--danger)]' : 'focus-within:shadow-[inset_0_0_0_1.5px_var(--fg)]',
          'max-h-[50dvh] overflow-y-auto overscroll-contain',
          className,
        )}
      >
        <div className="relative min-h-full">
          <div aria-hidden className={cn(line, 'min-h-9 text-fg', offers && 'pointer-coarse:pr-12')}>
            <Written value={value} lang={lang} refs={refs} selfId={selfId} at={typing?.start} mark={mark} />
          </div>
          <textarea
            ref={(el) => {
              area.current = el
              if (typeof ref === 'function') ref(el)
              else if (ref) ref.current = el
            }}
            rows={1}
            value={value}
            aria-label={label}
            aria-invalid={invalid || undefined}
            role="combobox"
            aria-autocomplete="list"
            aria-expanded={open}
            aria-controls={open ? list : undefined}
            aria-activedescendant={open ? `${list}-${current}` : undefined}
            placeholder={placeholder}
            spellCheck={false}
            autoComplete="off"
            autoCapitalize="off"
            autoCorrect="off"
            enterKeyHint={lines ? undefined : 'done'}
            onChange={(e) => {
              const { value: text, selectionEnd: end } = e.target
              setActive(0)
              setReplacing(null)
              // What is typed over a reference that is to be replaced looks for another one.
              const typed = replacing ? text.slice(replacing[0], end) : ''
              if (typed && !typed.startsWith('$')) {
                nextCaret.current = end + 3
                return onChange(`${text.slice(0, end - typed.length)}\${{${text.slice(end - typed.length)}`)
              }
              setCaret(end)
              onChange(text)
            }}
            onSelect={(e) => {
              const { selectionStart, selectionEnd } = e.currentTarget
              setCaret(selectionStart === selectionEnd ? selectionEnd : null)
              if (selectionStart !== replacing?.[0] || selectionEnd !== replacing[1]) setReplacing(null)
            }}
            onKeyDown={onKeyDown}
            onFocus={() => setFocused(true)}
            onBlur={onBlur}
            className={cn(line, 'absolute inset-0 block size-full resize-none overflow-hidden bg-transparent text-transparent caret-fg outline-none placeholder:font-sans placeholder:text-fg-subtle', offers && 'pointer-coarse:pr-12')}
          />
          {offers && (
            <span className="absolute right-1 bottom-0.5 hidden pointer-coarse:block">
              <IconButton label="Use Another Variable" tooltip={false} size="sm" tabIndex={-1} onPointerDown={(e) => e.preventDefault()} onMouseDown={(e) => e.preventDefault()} onClick={offer}>
                <Braces className="size-4" />
              </IconButton>
            </span>
          )}
        </div>
      </div>
      <RP.Portal>
        <RP.Content
          align="start"
          sideOffset={6}
          collisionPadding={8}
          onOpenAutoFocus={(e) => e.preventDefault()}
          onCloseAutoFocus={(e) => e.preventDefault()}
          onMouseDown={(e) => e.preventDefault()} // the caret stays in the field
          // On a phone it lies over Add, which would shine through.
          className="z-50 max-h-[min(282px,var(--radix-popover-content-available-height))] max-w-[calc(100vw-1rem)] min-w-[max(var(--radix-popover-trigger-width),min(320px,calc(100vw-1rem)))] origin-(--radix-popover-content-transform-origin) overflow-y-auto overscroll-contain rounded-menu bg-material p-1.5 shadow-float backdrop-blur-xl backdrop-saturate-150 data-[state=open]:animate-menu-in max-sm:bg-pane"
        >
          <ul role="listbox" id={list} aria-label="Variables to lead to">
            {matches.map((c, i) => (
              <Option key={c.path} id={`${list}-${i}`} active={i === current} onHover={() => setActive(i)} onTake={() => take(c)}>
                <ReferenceMark service={refs?.services.find((s) => s.id === (c.kind === 'service' ? c.serviceId : c.kind === 'shared' ? '' : selfId))} />
                <span className="min-w-0 truncate font-mono text-caption">
                  <span className="text-fg-muted">{c.path.slice(0, -c.key.length)}</span>
                  {c.key}
                </span>
              </Option>
            ))}
          </ul>
        </RP.Content>
      </RP.Portal>
    </RP.Root>
  )
}

/**
 * The value in its colours, under the field's own invisible text; a reference that leads nowhere is
 * underlined. `at` is where the list belongs.
 */
function Written({ value, lang, refs, selfId, at, mark }: { value: string; lang: Lang; refs: References | undefined; selfId?: string; at?: number; mark: Ref<HTMLSpanElement> }) {
  const marked = (text: string, start: number): ReactNode =>
    at !== undefined && at >= start && at < start + text.length ? (
      <>
        {text.slice(0, at - start)}
        <span ref={mark} />
        {text.slice(at - start)}
      </>
    ) : (
      text
    )
  const parts = useMemo(() => placed(value, lang), [value, lang])
  return (
    <>
      {parts.map((t, i) => {
        if (t.kind !== 'reference') return <Part key={i} token={t}>{marked(t.text, t.at)}</Part>
        const { ref } = splitReferences(t.text)[0]
        return <Reference key={i} text={t.text} broken={!!refs && !!ref && !!missing(refs, selfId, ref)} open={(text) => marked(text, t.at)} />
      })}
      {'​'}
    </>
  )
}

function Option({ id, active, onHover, onTake, children }: { id: string; active: boolean; onHover: () => void; onTake: () => void; children: ReactNode }) {
  const ref = useRef<HTMLLIElement>(null)
  useEffect(() => {
    if (active) ref.current?.scrollIntoView({ block: 'nearest' })
  }, [active])
  return (
    <li
      ref={ref}
      id={id}
      role="option"
      aria-selected={active}
      onMouseMove={onHover}
      onClick={onTake}
      className={cn('flex h-9 cursor-default items-center gap-2.5 rounded-control px-2.5', active && 'bg-surface-3')}
    >
      {children}
    </li>
  )
}
