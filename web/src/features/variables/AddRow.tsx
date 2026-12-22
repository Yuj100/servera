import { useLayoutEffect, useRef, useState, type ClipboardEvent, type MouseEvent } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { isValidKey, pastedEnv, type ParsedEnv } from '@/lib/dotenv'
import type { References } from '@/lib/types'
import { Line, nameField, Note } from './Line'
import { asName, refusal } from './model'
import { hold, show } from './rowElement'
import { useGone } from './useGone'
import { usePressed } from './usePressed'
import { useUnsaved } from './useUnsaved'
import { ValueField } from './ValueField'

export interface Draft {
  name: string
  value: string
  /** Why the server did not take it. */
  error?: string
}

/**
 * The new row of a list. A name, Tab or Enter, a value, Enter; then the next one. Text of a .env file
 * may be pasted here as anywhere, and "NAME=" goes on in the value.
 */
export function AddRow({
  draft,
  onChange,
  taken,
  refs,
  selfId,
  onAdd,
  onPaste,
  onEditThat,
  onClose,
}: {
  draft: Draft
  onChange: (draft: Draft) => void
  /** The names the list has. */
  taken: Set<string>
  refs: References | undefined
  selfId?: string
  onAdd: (name: string, value: string) => void
  onPaste: (env: ParsedEnv) => void
  /** The variable exists: change it instead, to what was typed here. */
  onEditThat: (name: string, value: string) => void
  onClose: (by?: 'escape') => void
}) {
  const { name, value } = draft
  const change = (next: Partial<Draft>) => onChange({ name, value, ...next })
  // What is wrong is said when someone goes on, not while they type.
  const [asked, setAsked] = useState(!!draft.error)
  const row = useRef<HTMLDivElement>(null)
  const nameRef = useRef<HTMLInputElement>(null)
  const valueRef = useRef<HTMLTextAreaElement>(null)
  // Opened with a name (someone looked for it, or the server refused it) it goes on at the value.
  const [named] = useState(!!name)
  useLayoutEffect(() => {
    ;(named ? valueRef : nameRef).current?.focus({ preventScroll: true })
    // On a phone it is two fields high, and its end may reach under what floats there.
    show(row.current)
  }, [named])

  const exists = taken.has(name)
  const why = exists ? `${name} exists already` : name ? refusal(name, value) : null
  // What is wrong is on the field it is about.
  const inName = !!why && (exists || !isValidKey(name) || name.length > 256)
  const typed = (next: string) => {
    const eq = next.indexOf('=')
    // KEY=value, typed or pasted in one go, is both.
    if (eq > 0) {
      change({ name: asName(next.slice(0, eq).trim()), value: next.slice(eq + 1) || value })
      valueRef.current?.focus()
      return
    }
    change({ name: asName(next) })
    setAsked(false)
  }
  const add = () => {
    setAsked(true)
    if (!name) return nameRef.current?.focus()
    if (why) return
    // The next one is typed where this one was.
    hold(row.current)
    onAdd(name, value)
    setAsked(false)
    nameRef.current?.focus()
  }
  const over = useRef(false)
  const close = (by?: 'escape') => {
    over.current = true
    onClose(by)
  }
  const pressed = usePressed()
  const onLeave = (to: Element | null) => {
    if (over.current || row.current?.contains(to)) return
    if (!name && !value) close()
    // Left with a name and a value it is done, as any field that is left.
    else if (name && value && !why) {
      onAdd(name, value)
      close()
    } else setAsked(true)
  }
  useGone(() => {
    // The page is gone, and with it what says why it could not be added.
    if (!over.current && value && (why || !name)) toast.error(`${name || 'The new variable'} was not added`, { duration: 10_000, description: why ?? 'It has no name' })
    onLeave(null)
  })
  useUnsaved(!!name || !!value)
  const onEnv = (e: ClipboardEvent) => {
    const env = pastedEnv(e.clipboardData.getData('text'))
    const found = Object.entries(env?.values ?? {})
    // One line, or anything once there is a name, is the value it was pasted into.
    if (!env || (e.target === valueRef.current && (name || found.length === 1))) return
    e.preventDefault()
    if (found.length === 1) {
      change({ name: found[0][0], value: found[0][1] })
      return valueRef.current?.focus()
    }
    onPaste(env)
    nameRef.current?.focus()
  }

  // The second press of a double click on Add Variable was not meant for the field that came under it.
  const begun = useRef(false)
  const onMouseDown = (e: MouseEvent) => {
    if (e.detail === 1) begun.current = true
    else if (!begun.current) e.preventDefault()
  }

  return (
    // The hairline is this box's, so the height is too: 52 px with it, like every row.
    <div ref={row} role="group" aria-label="New variable" onPaste={onEnv} onMouseDown={onMouseDown} className="min-h-[52px] scroll-mb-(--foot) *:min-h-0">
      <Line
        role="presentation"
        tight={false}
        name={
          <input
            ref={nameRef}
            value={name}
            aria-label="Name"
            aria-invalid={(asked && inName) || undefined}
            placeholder="NAME"
            spellCheck={false}
            autoComplete="off"
            autoCapitalize="off"
            enterKeyHint="next"
            onChange={(e) => typed(e.target.value)}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing) return
              if (e.key === 'Enter') {
                e.preventDefault()
                setAsked(true)
                if (isValidKey(name) && !exists) valueRef.current?.focus()
              }
              if (e.key === 'Escape') {
                e.stopPropagation()
                close('escape')
              }
            }}
            onBlur={(e) => {
              if (document.activeElement === e.currentTarget) return
              const to = e.relatedTarget ?? pressed.what()
              if (name) setAsked(true)
              pressed.after(() => onLeave(to))
            }}
            className={nameField}
          />
        }
        value={
          <ValueField
            ref={valueRef}
            value={value}
            onChange={(v) => change({ value: v })}
            refs={refs}
            selfId={selfId}
            name={name}
            label="Value"
            placeholder="Value, or $ for a reference"
            invalid={asked && !!why && !inName}
            onEnter={add}
            onEscape={() => close('escape')}
            onLeave={onLeave}
            className="-ml-3 max-sm:mt-2 max-sm:-mr-3"
          />
        }
        end={
          <Button variant="primary" disabled={!name || !!why} onClick={add} className="max-sm:-mr-3">
            Add
          </Button>
        }
        note={
          (asked && why) || draft.error ? (
            <Note tone="danger">
              {asked && why ? why : draft.error}
              {exists && (
                <Button
                  size="sm"
                  onClick={() => {
                    over.current = true
                    onEditThat(name, value)
                  }}
                >
                  Edit It
                </Button>
              )}
            </Note>
          ) : null
        }
      />
    </div>
  )
}
