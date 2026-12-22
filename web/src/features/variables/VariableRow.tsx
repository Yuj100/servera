import { Copy, Ellipsis, KeyRound, LockKeyhole, Pencil, TextCursorInput, Trash2, Undo2 } from 'lucide-react'
import { useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { CopyButton } from '@/components/ui/CopyButton'
import { Done } from '@/components/ui/DoneButton'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { Spinner } from '@/components/ui/Spinner'
import { Tooltip } from '@/components/ui/Tooltip'
import { copyText } from '@/lib/clipboard'
import { cn } from '@/lib/cn'
import { relativeTime } from '@/lib/format'
import { wholeReference } from '@/lib/references'
import type { References, Variable, VariableChange } from '@/lib/types'
import { Line, nameField, NameText, Note, valueButton, valueText } from './Line'
import { asName, leads, refusal, spoken, type Problem, type VariableList } from './model'
import { follow, rowOf, show } from './rowElement'
import { useAfterMenu } from './useAfterMenu'
import { useGone } from './useGone'
import { Value } from './Value'
import { ValueField } from './ValueField'

/** The part of a row that is being written, and what was typed there before the server refused it. */
export interface Cell {
  key: string
  what: 'value' | 'name'
  draft?: string
  error?: string
  /** Opens with the list, to choose another reference in the place of this one. */
  replace?: [number, number]
}

/**
 * One variable. A press shows its value where it stands, ready to be changed: Enter or leaving it
 * saves, Escape does not. What is wrong with it is a line under it, with what mends it.
 */
export function VariableRow({
  v,
  list,
  refs,
  selfId,
  names,
  shown,
  problem,
  cell,
  fresh,
  busy,
  saved,
  onOpen,
  onClose,
  onSave,
  onRename,
  onSeal,
  onPutBack,
  asks,
  onDelete,
}: {
  v: Variable
  list: VariableList
  refs: References | undefined
  selfId?: string
  /** The names of the list, which another variable cannot take. */
  names: Set<string>
  shown: boolean
  problem?: Problem
  cell: Cell | null
  fresh: boolean
  busy: boolean
  saved: boolean
  onOpen: (cell: Omit<Cell, 'key'>) => void
  onClose: () => void
  onSave: (value: string) => void
  onRename: (name: string) => void
  onSeal: () => void
  /** Gives it the value it had. None: it has that. */
  onPutBack?: () => void
  /** Nobody could put it back, so deleting it asks first. */
  asks: boolean
  onDelete: () => void
}) {
  // Closing a field by key leaves the focus where it was, on the row's value.
  const back = () => {
    onClose()
    follow(() => rowOf(v.key))
  }
  const change = list.changes[v.key]
  const copy = v.sealed || list.unreadable.includes(v.key) ? '' : (list.resolved[v.key] ?? v.value)
  return (
    <Line
      id={v.key}
      fresh={fresh}
      tight={cell?.what !== 'value'}
      onPress={cell ? undefined : () => onOpen({ what: 'value' })}
      name={
        cell?.what === 'name' ? (
          <RenameField from={v.key} cell={cell} names={names} onSave={onRename} onEscape={back} onClose={onClose} onRefused={(error, draft) => onOpen({ what: 'name', error, draft })} />
        ) : (
          <NameText>{v.key}</NameText>
        )
      }
      value={
        cell?.what === 'value' ? (
          <EditValue
            v={v}
            cell={cell}
            list={list}
            refs={refs}
            selfId={selfId}
            problem={problem}
            onSave={(value, by) => {
              onSave(value)
              if (by === 'enter') back()
            }}
            onClose={(by) => (by === 'leave' ? onClose() : back())}
            onRefused={(error, draft) => onOpen({ what: 'value', error, draft })}
          />
        ) : (
          <button
            type="button"
            data-value
            aria-label={`${v.key}: ${spoken(v, shown)}`}
            className={cn(valueText, valueButton)}
          >
            <Value v={v} list={list} refs={refs} selfId={selfId} shown={shown} />
          </button>
        )
      }
      end={
        <>
          {copy !== '' && !cell && (
            <span className="flex opacity-0 transition-opacity group-focus-within:opacity-100 group-hover:opacity-100 [@media(hover:none)]:hidden">
              <CopyButton value={copy} label="Copy Value" />
            </span>
          )}
          {busy ? <Spinner className="mr-1 size-3.5 animate-appear text-fg-subtle" label="Saving" /> : saved ? <Done>Saved</Done> : change && !cell ? <ChangeWord change={change} /> : null}
          <RowMenu v={v} copy={copy} onOpen={onOpen} onSeal={onSeal} onPutBack={onPutBack} asks={asks} onDelete={onDelete} />
        </>
      }
      note={
        cell?.what === 'name' && cell.error ? (
          <Note tone="danger">{cell.error}</Note>
        ) : problem && !cell ? (
          <Note tone="warning">
            {problem.text}
            <Button
              size="sm"
              onClick={() => {
                if (!problem.fix) return onOpen({ what: 'value', replace: problem.at })
                onSave(problem.fix.value)
                back()
              }}
            >
              {problem.fix ? `Use ${problem.fix.path}` : 'Choose Another'}
            </Button>
          </Note>
        ) : null
      }
    />
  )
}

function RowMenu({
  v,
  copy,
  onOpen,
  onSeal,
  onPutBack,
  asks,
  onDelete,
}: {
  v: Variable
  copy: string
  onOpen: (cell: Omit<Cell, 'key'>) => void
  onSeal: () => void
  onPutBack?: () => void
  asks: boolean
  onDelete: () => void
}) {
  const { then, onCloseAutoFocus } = useAfterMenu()
  return (
    <MenuRoot>
      <MenuTrigger asChild>
        <IconButton label={`More for ${v.key}`} tooltip={false} size="sm" className="-mr-2">
          <Ellipsis className="size-[18px]" />
        </IconButton>
      </MenuTrigger>
      <MenuContent onCloseAutoFocus={onCloseAutoFocus}>
        <MenuItem icon={v.sealed ? <KeyRound /> : <Pencil />} onSelect={() => then(() => onOpen({ what: 'value' }))}>
          {v.sealed ? 'Replace Value' : 'Edit Value'}
        </MenuItem>
        {copy !== '' && (
          <MenuItem icon={<Copy />} onSelect={() => void copyText(copy, v.key)}>
            Copy Value
          </MenuItem>
        )}
        {!v.sealed && (
          <MenuItem icon={<TextCursorInput />} onSelect={() => then(() => onOpen({ what: 'name' }))}>
            Rename
          </MenuItem>
        )}
        {!v.sealed && v.value !== '' && !wholeReference(v.value) && (
          <MenuItem icon={<LockKeyhole />} onSelect={() => then(onSeal)}>
            Seal…
          </MenuItem>
        )}
        {onPutBack && (
          <MenuItem icon={<Undo2 />} onSelect={onPutBack}>
            Put Back
          </MenuItem>
        )}
        <MenuSeparator />
        <MenuItem danger icon={<Trash2 />} onSelect={() => then(onDelete)}>
          {asks ? 'Delete…' : 'Delete'}
        </MenuItem>
      </MenuContent>
    </MenuRoot>
  )
}

/** One that the next deploy takes away; until then it can be put back. */
export function DeletedRow({ name, change, busy, onPutBack }: { name: string; change: VariableChange; busy: boolean; onPutBack: () => void }) {
  return (
    <Line
      id={name}
      name={<NameText gone>{name}</NameText>}
      // On a phone the word stands where the value did, so the row keeps its height.
      value={
        <span className="block py-2 text-caption leading-5 sm:hidden">
          <ChangeWord change={change} />
        </span>
      }
      end={
        <>
          <span className="mr-2 max-sm:hidden">
            <ChangeWord change={change} />
          </span>
          <Button size="sm" loading={busy} onClick={onPutBack}>
            Put Back
          </Button>
        </>
      }
    />
  )
}

const words: Record<VariableChange['change'], string> = { added: 'Added', edited: 'Edited', removed: 'Deleted' }

/** What was done to it since the last deploy; who and when, on resting there. */
function ChangeWord({ change }: { change: VariableChange }) {
  const by = [change.by, change.at && relativeTime(change.at)].filter(Boolean).join(', ')
  return (
    <Tooltip content={by ? `${by}, not deployed yet` : 'Not deployed yet'}>
      <span className="inline-block text-caption text-change animate-label-in">{words[change.change]}</span>
    </Tooltip>
  )
}

/** The value in the open, in a field that stands exactly where it stood. */
function EditValue({
  v,
  cell,
  list,
  refs,
  selfId,
  problem,
  onSave,
  onClose,
  onRefused,
}: {
  v: Variable
  cell: Cell
  list: VariableList
  refs: References | undefined
  selfId?: string
  problem?: Problem
  onSave: (value: string, by: 'enter' | 'leave') => void
  onClose: (by: 'enter' | 'leave' | 'escape') => void
  onRefused: (why: string, draft: string) => void
}) {
  const [text, setText] = useState(cell.draft ?? v.value)
  const field = useRef<HTMLTextAreaElement>(null)
  const over = useRef(false) // saved or closed: the blur that follows says nothing new
  useLayoutEffect(() => {
    const el = field.current
    if (!el) return
    el.focus({ preventScroll: true })
    // What was typed before goes on at its end; a value that stands there is typed over.
    if (cell.replace) el.setSelectionRange(...cell.replace)
    else if (cell.draft === undefined) el.select()
    else el.setSelectionRange(el.value.length, el.value.length)
    // A long value may reach under the edge of the window.
    show(rowOf(v.key))
  }, [cell, v.key])
  const finish = (by: 'enter' | 'leave', value = text) => {
    if (over.current) return
    const why = refusal(v.key, value)
    if (why) return onRefused(why, value)
    over.current = true
    // A sealed value left empty was not replaced.
    if (v.sealed ? value === '' : value === v.value) onClose(by)
    else onSave(value, by)
  }
  useGone(() => finish('leave'))
  const under = cell.error ? <span className="text-danger">{cell.error}</span> : leadsTo(v, list, problem)
  return (
    <>
      <ValueField
        ref={field}
        value={text}
        onChange={setText}
        refs={refs}
        selfId={selfId}
        name={v.key}
        label={`Value of ${v.key}`}
        placeholder={v.sealed ? 'New value' : 'Value, or $ for a reference'}
        invalid={!!cell.error}
        replace={cell.replace}
        onReplaced={(value) => finish('enter', value)}
        onEnter={() => finish('enter')}
        onEscape={() => {
          over.current = true
          onClose('escape')
        }}
        onLeave={() => finish('leave')}
        className="-ml-3 max-sm:-mr-3"
      />
      {/* Its place stays while something else is typed, so nothing moves. */}
      {under && (
        <div role={cell.error ? 'alert' : undefined} className={cn('pt-1.5 pb-1 text-caption leading-5 text-fg-muted', !cell.error && text !== v.value && 'invisible')}>
          {under}
        </div>
      )}
    </>
  )
}

/** What a value that leads elsewhere leads to now, or why it leads nowhere. */
function leadsTo(v: Variable, list: VariableList, problem?: Problem): ReactNode {
  const resolved = list.resolved[v.key]
  if (!leads(v.value)) return null
  if (problem) return <span className="text-warning">{problem.text}</span>
  if (list.unreadable.includes(v.key)) return 'Leads to a sealed value'
  if (!resolved) return resolved === '' ? 'Leads to an empty value' : null
  return <span className="font-mono break-all whitespace-pre-wrap select-text">{resolved}</span>
}

function RenameField({
  from,
  cell,
  names,
  onSave,
  onEscape,
  onClose,
  onRefused,
}: {
  from: string
  cell: Cell
  names: Set<string>
  onSave: (name: string) => void
  onEscape: () => void
  onClose: () => void
  onRefused: (why: string, draft: string) => void
}) {
  const [name, setName] = useState(cell.draft ?? from)
  const field = useRef<HTMLInputElement>(null)
  const over = useRef(false)
  useLayoutEffect(() => {
    field.current?.focus({ preventScroll: true })
    field.current?.select()
  }, [])
  const finish = (by: 'enter' | 'leave') => {
    if (over.current) return
    if (name === from || (by === 'leave' && name === '')) {
      over.current = true
      return by === 'enter' ? onEscape() : onClose()
    }
    const why = refusal(name, '') ?? (names.has(name) ? `${name} exists already` : null)
    if (why) return onRefused(why, name)
    over.current = true
    onSave(name)
  }
  useGone(() => finish('leave'))
  return (
    <input
      ref={field}
      value={name}
      aria-label={`Name of ${from}`}
      aria-invalid={!!cell.error || undefined}
      spellCheck={false}
      autoComplete="off"
      autoCapitalize="off"
      enterKeyHint="done"
      onChange={(e) => setName(asName(e.target.value))}
      onKeyDown={(e) => {
        if (e.nativeEvent.isComposing) return
        if (e.key === 'Enter') finish('enter')
        if (e.key === 'Escape') {
          e.stopPropagation()
          over.current = true
          onEscape()
        }
      }}
      onBlur={(e) => document.activeElement !== e.currentTarget && finish('leave')}
      className={nameField}
    />
  )
}
