import { Copy, Ellipsis, Globe, KeyRound, LockKeyhole, Pencil, Trash2, Undo2 } from 'lucide-react'
import { RenameIcon } from '@/components/ui/acts'
import { useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { CopyButton } from '@/components/ui/CopyButton'
import { Done } from '@/components/ui/DoneButton'
import { IconButton } from '@/components/ui/IconButton'
import { MenuCheckItem, MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { Spinner } from '@/components/ui/Spinner'
import { Tooltip } from '@/components/ui/Tooltip'
import { copyText } from '@/lib/clipboard'
import { cn } from '@/lib/cn'
import { relativeTime } from '@/lib/format'
import { wholeReference } from '@/lib/references'
import type { References, Variable, VariableChange } from '@/lib/types'
import { Followed, Line, nameField, NameText, Note, OnHover, valueButton, valueText } from './Line'
import { asName, leads, refusal, spoken, type Problem, type VariableList } from './model'
import { follow, rowOf, show } from './rowElement'
import { useAfterMenu } from './useAfterMenu'
import { useGone } from './useGone'
import { usePressed } from './usePressed'
import { useUnsaved } from './useUnsaved'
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
  onService,
  serviceBusy,
  cell,
  fresh,
  busy,
  saved,
  onOpen,
  onRefused,
  onClose,
  onSave,
  onRename,
  onSeal,
  onPutBack,
  onPublic,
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
  /** Puts the deleted service back that it leads to. None: this person may not. */
  onService?: (gone: NonNullable<Problem['gone']>) => void
  serviceBusy: boolean
  cell: Cell | null
  fresh: boolean
  busy: boolean
  saved: boolean
  onOpen: (cell: Omit<Cell, 'key'>) => void
  /** What was typed cannot be saved, whether its field is still open or not. */
  onRefused: (cell: Omit<Cell, 'key'>) => void
  onClose: () => void
  onSave: (value: string) => void
  onRename: (name: string) => void
  onSeal: () => void
  /** Gives it the value it had. None: it has that. */
  onPutBack?: () => void
  onPublic: (on: boolean) => void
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
      tight={!cell}
      onPress={cell ? undefined : () => onOpen({ what: 'value' })}
      name={
        cell?.what === 'name' ? (
          <RenameField
            from={v.key}
            cell={cell}
            names={names}
            onSave={(name, stays) => {
              onRename(name)
              if (stays) follow(() => rowOf(name))
            }}
            onEscape={back}
            onClose={onClose}
            onRefused={(error, draft) => onRefused({ what: 'name', error, draft })}
          />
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
            onRefused={(error, draft) => onRefused({ what: 'value', error, draft })}
          />
        ) : (
          <>
            <button type="button" data-value aria-label={`${v.key}: ${spoken(v, shown)}`} className={cn(valueText, valueButton)}>
              <Value v={v} list={list} refs={refs} selfId={selfId} shown={shown} />
            </button>
            {copy !== '' && !cell && (
              <OnHover>
                <CopyButton value={copy} label={`Copy ${v.key}`} />
              </OnHover>
            )}
          </>
        )
      }
      end={
        <>
          {busy ? <Spinner className="size-3.5 animate-appear text-fg-subtle" label="Saving" /> : saved ? <Done>Saved</Done> : change && !cell ? <ChangeWord change={change} /> : null}
          <RowMenu v={v} copy={copy} isPublic={!!list.public?.includes(v.key)} onOpen={onOpen} onSeal={onSeal} onPutBack={onPutBack} onPublic={onPublic} asks={asks} onDelete={onDelete} />
        </>
      }
      note={
        cell?.what === 'name' && cell.error ? (
          <Note tone="danger">{cell.error}</Note>
        ) : problem && !cell ? (
          <Note tone="warning">
            {problem.text}
            {problem.gone && onService ? (
              <Button size="sm" loading={serviceBusy} onClick={() => onService(problem.gone!)}>
                Put Back
              </Button>
            ) : (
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
            )}
          </Note>
        ) : null
      }
    />
  )
}

function RowMenu({
  v,
  copy,
  isPublic,
  onOpen,
  onSeal,
  onPutBack,
  onPublic,
  asks,
  onDelete,
}: {
  v: Variable
  copy: string
  isPublic: boolean
  onOpen: (cell: Omit<Cell, 'key'>) => void
  onSeal: () => void
  onPutBack?: () => void
  onPublic: (on: boolean) => void
  asks: boolean
  onDelete: () => void
}) {
  const { then, onCloseAutoFocus } = useAfterMenu()
  return (
    <MenuRoot>
      <MenuTrigger asChild>
        <IconButton label={`More for ${v.key}`} tooltip={false} size="sm" className="-mr-2 max-sm:relative max-sm:after:absolute max-sm:after:inset-x-0 max-sm:after:-top-2 max-sm:after:-bottom-7">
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
          <MenuItem icon={<RenameIcon />} onSelect={() => then(() => onOpen({ what: 'name' }))}>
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
        <MeantPublic now={isPublic} onChange={onPublic} />
        <MenuSeparator />
        <MenuItem danger icon={<Trash2 />} onSelect={() => then(onDelete)}>
          {asks ? 'Delete…' : 'Delete'}
        </MenuItem>
      </MenuContent>
    </MenuRoot>
  )
}

/** Said on a deployment that was held back for it (ADR 0105); here it is seen, and taken back. It stays while the menu is open. */
function MeantPublic({ now, onChange }: { now: boolean; onChange: (on: boolean) => void }) {
  const [then] = useState(now)
  return then || now ? (
    <MenuCheckItem icon={<Globe />} checked={now} onChange={onChange}>
      Meant to Be Public
    </MenuCheckItem>
  ) : null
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
          <span className="mr-1 max-sm:hidden">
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
  const opened = useRef(false)
  useLayoutEffect(() => {
    const el = field.current
    // Left with what it cannot save, it says so and leaves the focus where it went.
    if (!el || (opened.current && cell.error)) return
    opened.current = true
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
  useUnsaved(text !== v.value)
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
        onLeave={() => field.current && finish('leave')} // gone by now, it has said so itself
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
  return (
    <span className="font-mono wrap-anywhere whitespace-pre-wrap select-text">
      <Followed>{resolved}</Followed>
    </span>
  )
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
  /** `stays`: the focus goes on in the row. */
  onSave: (name: string, stays: boolean) => void
  onEscape: () => void
  onClose: () => void
  onRefused: (why: string, draft: string) => void
}) {
  const [name, setName] = useState(cell.draft ?? from)
  const field = useRef<HTMLInputElement>(null)
  const over = useRef(false)
  const opened = useRef(false)
  useLayoutEffect(() => {
    if (opened.current && cell.error) return
    opened.current = true
    field.current?.focus({ preventScroll: true })
    field.current?.select()
  }, [cell])
  const finish = (by: 'enter' | 'leave', stays = by === 'enter') => {
    if (over.current) return
    if (name === from || (by === 'leave' && name === '')) {
      over.current = true
      return by === 'enter' ? onEscape() : onClose()
    }
    const why = refusal(name, '') ?? (names.has(name) ? `${name} exists already` : null)
    if (why) return onRefused(why, name)
    over.current = true
    onSave(name, stays)
  }
  useGone(() => finish('leave'))
  useUnsaved(name !== from)
  const pressed = usePressed()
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
      onBlur={(e) => {
        if (document.activeElement === e.currentTarget) return
        const stays = !!rowOf(from)?.contains(e.relatedTarget ?? pressed.what())
        pressed.after(() => field.current && finish('leave', stays))
      }}
      className={nameField}
    />
  )
}
