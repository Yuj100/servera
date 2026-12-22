import { Copy, Ellipsis, Eye, EyeOff, FileText, Plus, Search, X } from 'lucide-react'
import { useEffect, useEffectEvent, useMemo, useRef, useState, type RefObject } from 'react'
import { toast } from 'sonner'
import { ActionRow, EmptyRow, Group } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { PageError } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuItem, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { errorMessage, isApiError } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { useDeleted, usePutBack } from '@/lib/deleted'
import { pastedEnv, type ParsedEnv } from '@/lib/dotenv'
import { pluralize } from '@/lib/format'
import { isTypingTarget, overlayOpen } from '@/lib/platform'
import { useRowsLastTime } from '@/lib/rowsLastTime'
import type { Variable, VariablesPatch } from '@/lib/types'
import { useIsProjectAdmin } from '@/lib/workspace'
import { AddRow, type Draft } from './AddRow'
import { asName, asText, counts, found, inverse, leftOut, named, news, problems, renamed, rowsOf, said, toCopy, type VariableList } from './model'
import { Provided } from './Provided'
import { fold, follow, inView, rowOf } from './rowElement'
import { TextDialog, type TextDraft } from './TextDialog'
import { useAfterMenu } from './useAfterMenu'
import { useEdits, useMarked } from './useEdits'
import { useReferences, type VariableScope } from './useReferences'
import { useUnsaved } from './useUnsaved'
import { DeletedRow, VariableRow, type Cell } from './VariableRow'

/** With more than this a list has a search field. */
const MANY = 12

/** Every row that takes a name another had is one more. */
let rowsMade = 0

/** The messages whose button opens something on the page. */
const FIELD = 'variables.field'
const TEXT = 'variables.text'

/** Asked before what nobody can take back. */
interface Question {
  title: string
  description: string
  confirmLabel: string
  danger?: boolean
  /** The variable it is about. Left as it is, it has the focus again. */
  about?: string
  yes: () => Promise<unknown>
}

/**
 * Variables (experience.md, "A service"): a list of names and values and nothing more, of a service or
 * those a project shares. Everything is done in the rows; what concerns all of them is in the menu.
 */
export function Variables({
  scope,
  list: answer,
  error,
  onRetry,
  deployed,
  send,
  settled,
  putBack,
}: {
  scope: VariableScope
  /** What the server says, once all of it is here. */
  list: VariableList | undefined
  error?: unknown
  onRetry: () => void
  /** Something runs with these, so that a change waits for a deploy. */
  deployed: boolean
  /** Saves; resolves when the server took it. */
  send: (patch: VariablesPatch) => Promise<unknown>
  /** Resolves when the list has the server's answer to what was sent. */
  settled: () => Promise<unknown>
  /** Gives one back what the running deployment has. None where the server cannot. */
  putBack?: (key: string) => Promise<unknown>
}) {
  const { list, edit, busy, inTurn } = useEdits(answer, { deployed, send, settled })
  const { refs, settled: known } = useReferences(scope, list?.variables)
  const selfId = scope.serviceId

  const [shown, setShown] = useState(false)
  const [find, setFind] = useState('')
  const [cell, setCell] = useState<Cell | null>(null)
  const [draft, setDraft] = useState<Draft | null>(null)
  const [text, setText] = useState<TextDraft | null>(null)
  const [question, setQuestion] = useState<Question | null>(null)
  const [asking, setAsking] = useState<'open' | 'busy' | null>(null)
  const [returning, setReturning] = useState<ReadonlySet<string>>(new Set())
  /** What a value was before it was edited here, where the server cannot give it back. */
  const [before, setBefore] = useState<Record<string, string>>({})
  /** The rows of names that were renamed: a variable keeps its row, and what that holds, under a new name. */
  const [rowIds, setRowIds] = useState<Record<string, string>>({})
  const [fresh, markFresh] = useMarked(1800)
  const [saved, markSaved] = useMarked(1600)
  const searchField = useRef<HTMLInputElement>(null)
  const adder = useRef<HTMLSpanElement>(null)
  const pageMenu = useRef<HTMLDivElement>(null)

  const names = useMemo(() => new Set(list?.variables.map((v) => v.key)), [list])
  const rows = useMemo(() => (list ? rowsOf(list, !!putBack) : []), [list, putBack])
  const everyDeleted = useDeleted().data?.items
  const deleted = useMemo(() => everyDeleted?.filter((d) => d.kind === 'service' && d.projectId === scope.projectId), [everyDeleted, scope.projectId])
  const wrong = useMemo(() => (list && refs ? problems(list, refs, selfId, deleted).rows : {}), [list, refs, selfId, deleted])
  // Said by the server alone, so as of its last answer: an edit on its way does not make it untrue.
  const further = useMemo(() => (answer && refs ? problems(answer, refs, selfId, deleted).rest : []), [answer, refs, selfId, deleted])
  const ready = !!list && known
  const lastTime = useRowsLastTime(`${selfId ?? scope.projectId}.${scope.environmentId}`, ready ? rows.length : undefined, 3)

  const canPutBack = useIsProjectAdmin(scope.projectId)
  const service = usePutBack()

  useUnsaved(busy.size > 0)

  /** What is being written: a part of a row, true for the new row, false for nothing; undefined once the page is gone. */
  const writing = useRef<Cell | boolean | undefined>(undefined)
  useEffect(() => {
    writing.current = cell ?? (!!draft?.name || !!draft?.value)
    return () => void (writing.current = undefined)
  }, [cell, draft])
  // A message that opens something here goes with the page.
  useEffect(() => () => [FIELD, TEXT].forEach((id) => toast.dismiss(id)), [])
  /** Another row may have been opened by the time this one is done. */
  const close = (key: string) => setCell((c) => (c?.key === key ? null : c))

  // ---- what can be done -------------------------------------------------------------------------

  const ask = (q: Question) => {
    setQuestion(q)
    setAsking('open')
  }
  /** What runs still has it, so the server can give it back; deleted, it stays in the list until the next deploy. */
  const stays = (key: string) => deployed && !!putBack && list!.changes[key]?.change !== 'added'
  /** Nobody can read its value and no deployment has it: once it is gone, it is gone. */
  const irreplaceable = (v: Variable) => !!v.sealed && !stays(v.key)
  /** Saves a patch and says what it did, with the way back. */
  const commit = async (patch: VariablesPatch, unread: ParsedEnv['errors'] = []) => {
    const back = inverse(list!, patch)
    const words = said(counts(list!, patch))
    markFresh(Object.keys(patch.set ?? {}))
    await edit(patch)
    toast(words, {
      duration: 10_000,
      description: leftOut(unread),
      action: back ? { label: 'Put Back', onClick: () => void edit(back).catch(refused) } : undefined,
    })
  }
  const paste = (env: ParsedEnv) => {
    const set = news(list!, env.values)
    if (Object.keys(set).length === 0) {
      const pasted = Object.keys(env.values)
      return void toast(pasted.length === 1 ? `${pasted[0]} has that value already` : 'They are all here already', { id: 'variables.nothing-new' })
    }
    setFind('')
    const lost = list!.variables.filter((v) => v.key in set && irreplaceable(v)).map((v) => v.key)
    if (lost.length === 0) return void commit({ set }, env.errors).catch(refused)
    ask({
      title: `Replace ${lost.length === 1 ? lost[0] : `${lost.length} sealed values`}?`,
      description: lost.length === 1 ? 'It is sealed, so nobody has its value to put back.' : 'Nobody has their values to put back.',
      confirmLabel: 'Replace',
      danger: true,
      yes: () => commit({ set }, env.errors),
    })
  }
  /** A refusal is said where it was written, with what was typed; or beside it, once someone writes elsewhere or has left. */
  const notSaved = (what: string, e: unknown, there: (error: string) => void, again: () => void) => {
    if (writing.current === false) return there(errorMessage(e))
    toast.error(what, { duration: 10_000, description: errorMessage(e), action: { label: 'Try Again', onClick: again } })
  }
  /** The same for what cannot even be sent: trying it again takes its field, and that takes the page. */
  const refusedIn = (c: Cell) => {
    const now = writing.current
    if (typeof now === 'object' && now.key === c.key && now.what === c.what) return setCell(c)
    toast.error(`${c.key} was not ${c.what === 'name' ? 'renamed' : 'saved'}`, {
      duration: 10_000,
      description: c.error,
      ...(now !== undefined && { id: FIELD, action: { label: 'Try Again', onClick: () => reopen(() => setCell(c)) } }),
    })
  }
  const add = (name: string, value: string) => {
    if (!named(name, find)) setFind('')
    setDraft({ name: '', value: '' })
    const send = () => {
      markFresh([name])
      edit({ set: { [name]: value } }).then(
        // In a long list it may have landed where nobody is looking.
        () => void (inView(name) || toast(`${name} added`)),
        (e: unknown) => notSaved(`${name} was not saved`, e, (error) => setDraft({ name, value, error }), send),
      )
    }
    send()
  }
  const save = (key: string, value: string) => {
    const old = list!.variables.find((v) => v.key === key)
    close(key)
    edit({ set: { [key]: value } }).then(
      () => {
        markSaved([key])
        if (!putBack && old && !old.sealed) setBefore((b) => (key in b ? b : { ...b, [key]: old.value }))
      },
      (e: unknown) => notSaved(`${key} was not saved`, e, (error) => setCell({ key, what: 'value', draft: value, error }), () => save(key, value)),
    )
  }
  const rename = (from: string, to: string) => {
    const move = (a: string, b: string) => {
      const other = `${a} ${++rowsMade}`
      setRowIds((ids) => ({ ...ids, [b]: ids[a] ?? a, [a]: other }))
    }
    // What a deployment has stays in the list as deleted, beside a new row.
    const moves = !stays(from)
    close(from)
    markFresh([to])
    if (moves) move(from, to)
    edit(renamed(list!, from, to, refs, selfId)).catch((e: unknown) => {
      if (moves) move(to, from)
      notSaved(`${from} was not renamed`, e, (error) => setCell({ key: from, what: 'name', draft: to, error }), () => rename(from, to))
    })
  }
  const drop = async (key: string) => {
    const back = inverse(list!, { remove: [key] })
    const left = !stays(key)
    const row = rowOf(key)
    // The focus goes on with the row, or to the one that takes its place.
    const next = row?.nextElementSibling ?? row?.previousElementSibling
    const goOn = () => follow(() => (!left ? rowOf(key) : next?.isConnected ? next : adder.current))
    if (left) await fold(row)
    goOn()
    await edit({ remove: [key] })
    goOn() // a question stood over the list until now
    if (left) toast(`${key} deleted`, { duration: 10_000, action: back ? { label: 'Put Back', onClick: () => void edit(back).catch(refused) } : undefined })
  }
  const remove = (v: Variable) => {
    const { key } = v
    if (!irreplaceable(v)) return void drop(key).catch(refused)
    ask({ title: `Delete ${key}?`, description: 'It is sealed, so nobody has its value to put back.', confirmLabel: 'Delete', danger: true, about: key, yes: () => drop(key) })
  }
  const seal = (key: string) =>
    ask({
      title: `Seal ${key}?`,
      description: 'Nobody can read it again. Deployments still get it.',
      confirmLabel: 'Seal',
      about: key,
      yes: () => edit({ seal: [key] }).finally(() => follow(() => rowOf(key))),
    })
  const giveBack = async (key: string) => {
    if (!putBack) {
      const value = before[key]
      setBefore(({ [key]: _, ...rest }) => rest)
      return edit({ set: { [key]: value } }).then(() => markSaved([key]), refused)
    }
    setReturning((r) => new Set(r).add(key))
    await inTurn([key], () => putBack(key)).catch(() => {})
    setReturning((r) => new Set([...r].filter((k) => k !== key)))
    follow(() => rowOf(key))
  }
  const closeText = (unsaved?: TextDraft) => {
    setText(null)
    follow(() => pageMenu.current)
    if (!unsaved) return
    toast('The text was not saved', { id: TEXT, duration: 10_000, action: { label: 'Put Back', onClick: () => reopen(() => setText(unsaved)) } })
  }
  const canGiveBack = (key: string) => (putBack ? list!.changes[key]?.change === 'edited' : key in before)

  // ---- anywhere on the page ---------------------------------------------------------------------

  const elsewhere = (e: Event) => !ready || e.defaultPrevented || isTypingTarget(e.target) || overlayOpen()
  const onPaste = useEffectEvent((e: ClipboardEvent) => {
    if (elsewhere(e)) return
    const env = pastedEnv(e.clipboardData?.getData('text') ?? '')
    if (!env) return
    e.preventDefault()
    paste(env)
  })
  const onKey = useEffectEvent((e: KeyboardEvent) => {
    if (e.key !== '/' || e.metaKey || e.ctrlKey || e.altKey || elsewhere(e) || !searchField.current) return
    e.preventDefault()
    searchField.current.focus()
  })
  useEffect(() => {
    window.addEventListener('paste', onPaste)
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('paste', onPaste)
      window.removeEventListener('keydown', onKey)
    }
  }, [])

  // ---- the page ---------------------------------------------------------------------------------

  if (error && !list) {
    // Who may only look around may not read these (internal/server/access.go).
    if (isApiError(error) && error.status === 403) {
      return (
        <Group>
          <EmptyRow>Viewers cannot see variables</EmptyRow>
        </Group>
      )
    }
    return <PageError message={errorMessage(error)} onRetry={onRetry} />
  }

  const looking = find.trim() !== ''
  const listed = looking ? rows.filter((r) => found(r, find)) : rows
  const provided = list?.provided ?? []
  const nothing = looking && listed.length === 0 && !provided.some((n) => named(n, find))
  const startAdding = () => setDraft({ name: nothing ? asName(find.trim()).toUpperCase() : '', value: '' })
  const listMenu = list && (
    <div ref={pageMenu} className="flex">
      <ListMenu empty={names.size === 0} shown={shown} onText={() => setText({ from: list, text: asText(list) })} onCopy={() => void copyAll(list)} onShow={() => setShown((s) => !s)} />
    </div>
  )

  return (
    <>
      {(ready ? rows.length > MANY || find : lastTime > MANY) && (
        <div className="mb-4 flex h-9 items-center justify-end">{ready && <SearchField ref={searchField} value={find} onChange={setFind} />}</div>
      )}
      {!ready ? (
        // The last ones are Add Variable, and what Servera provides to a service.
        <SkeletonRows rows={lastTime + (selfId ? 2 : 1)} />
      ) : (
        <Group>
          {listed.length > 0 && (
            <div role="list" className="border-b-0 *:border-b *:border-border">
              {listed.map(({ key, v, gone }) =>
                v ? (
                  <VariableRow
                    key={rowIds[key] ?? key}
                    v={v}
                    list={list}
                    refs={refs}
                    selfId={selfId}
                    names={names}
                    shown={shown}
                    problem={wrong[key]}
                    onService={canPutBack ? (d) => service.mutate(d) : undefined}
                    serviceBusy={service.isPending}
                    cell={cell?.key === key ? cell : null}
                    fresh={fresh.has(key)}
                    busy={busy.has(key) || returning.has(key)}
                    saved={saved.has(key)}
                    onOpen={(c) => setCell({ key, ...c })}
                    onRefused={(c) => refusedIn({ key, ...c })}
                    onClose={() => close(key)}
                    onSave={(value) => save(key, value)}
                    onRename={(to) => rename(key, to)}
                    onSeal={() => seal(key)}
                    onPutBack={canGiveBack(key) ? () => void giveBack(key) : undefined}
                    asks={irreplaceable(v)}
                    onDelete={() => remove(v)}
                  />
                ) : (
                  <DeletedRow key={rowIds[key] ?? key} name={key} change={gone!} busy={returning.has(key)} onPutBack={() => void giveBack(key)} />
                ),
              )}
            </div>
          )}
          {further.map((line) => (
            <EmptyRow key={line}>
              <span role="status" className="text-warning">
                {line}
              </span>
            </EmptyRow>
          ))}
          {nothing && <EmptyRow>Nothing is called “{find.trim()}”</EmptyRow>}
          {draft ? (
            <AddRow
              draft={draft}
              onChange={setDraft}
              taken={names}
              refs={refs}
              selfId={selfId}
              onAdd={add}
              onPaste={paste}
              onEditThat={(key, value) => {
                setDraft(null)
                setFind('')
                setCell({ key, what: 'value', draft: value || undefined })
              }}
              onClose={(by) => {
                setDraft(null)
                if (by === 'escape') follow(() => adder.current)
              }}
            />
          ) : rows.length === 0 ? (
            <EmptyRow
              action={
                <>
                  <Button variant="primary" size="sm" onClick={startAdding}>
                    <span ref={adder}>Add Variable</span>
                  </Button>
                  {listMenu}
                </>
              }
            >
              No variables yet
              {/* A phone has no .env file to copy from. */}
              <span className="max-sm:hidden">. A .env file can be pasted here.</span>
            </EmptyRow>
          ) : (
            <ActionRow icon={<Plus />} onPress={startAdding} end={listMenu}>
              <span ref={adder}>Add Variable</span>
            </ActionRow>
          )}
          {provided.length > 0 && <Provided names={provided} values={list.resolved} find={find.trim()} shown={shown} />}
        </Group>
      )}

      {text && <TextDialog draft={text} refs={refs} selfId={selfId} onSave={commit} onClose={closeText} />}
      <ConfirmDialog
        open={asking !== null}
        onOpenChange={(o) => {
          if (o) return
          setAsking(null)
          const about = question?.about
          if (about) follow(() => rowOf(about))
        }}
        title={question?.title ?? ''}
        description={question?.description}
        confirmLabel={question?.confirmLabel ?? ''}
        danger={question?.danger}
        loading={asking === 'busy'}
        onConfirm={() => {
          setAsking('busy')
          void question!
            .yes()
            .catch(refused)
            .finally(() => setAsking(null))
        }}
      />
    </>
  )
}

const refused = (e: unknown) => void toast.error(errorMessage(e))

/** Opens something from a message. Once that loses the focus it hands it back to what had it before, over what opens. */
const reopen = (open: () => void) => {
  if (document.activeElement instanceof HTMLElement) document.activeElement.blur()
  open()
}

async function copyAll(list: VariableList) {
  const { text, count, left } = toCopy(list)
  if (count === 0) return void toast(left === 1 ? 'It is sealed, so nobody can copy it' : 'They are all sealed, so nobody can copy them')
  await copyText(text, pluralize(count, 'variable'), left > 0 ? { next: `${left} sealed ${left === 1 ? 'one is' : 'ones are'} left out` } : {})
}

function SearchField({ ref, value, onChange }: { ref: RefObject<HTMLInputElement | null>; value: string; onChange: (value: string) => void }) {
  return (
    <div className="relative min-w-0 flex-1">
      <Search aria-hidden className="pointer-events-none absolute top-1/2 left-3.5 size-4 -translate-y-1/2 text-fg-subtle" />
      <input
        ref={ref}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={(e) => {
          if (e.key !== 'Escape') return
          // One step at a time: what is looked for, then the field.
          e.stopPropagation()
          if (value) onChange('')
          else e.currentTarget.blur()
        }}
        aria-label="Search variables"
        placeholder="Search"
        spellCheck={false}
        autoComplete="off"
        autoCapitalize="off"
        className="h-9 w-full rounded-full bg-[var(--field)] pr-9 pl-10 text-body outline-none transition-[background-color,box-shadow] placeholder:text-fg-subtle focus:bg-bg focus:shadow-[inset_0_0_0_1.5px_var(--fg)]"
      />
      {value && (
        <button
          type="button"
          aria-label="Clear"
          onClick={() => {
            onChange('')
            ref.current?.focus()
          }}
          className="absolute top-1 right-1 flex size-7 items-center justify-center rounded-full text-fg-muted transition-colors hover:bg-surface-3 hover:text-fg"
        >
          <X className="size-4" />
        </button>
      )}
    </div>
  )
}

/** What can be done with all of them at once. */
function ListMenu({ empty, shown, onText, onCopy, onShow }: { empty: boolean; shown: boolean; onText: () => void; onCopy: () => void; onShow: () => void }) {
  const { then, onCloseAutoFocus } = useAfterMenu()
  return (
    <MenuRoot>
      <MenuTrigger asChild>
        <IconButton label="More for All Variables" tooltip={false} size="sm" className="-mr-2">
          <Ellipsis className="size-[18px]" />
        </IconButton>
      </MenuTrigger>
      <MenuContent align="end" onCloseAutoFocus={onCloseAutoFocus}>
        <MenuItem icon={<FileText />} onSelect={() => then(onText)}>
          Edit as Text
        </MenuItem>
        <MenuItem icon={<Copy />} disabled={empty} onSelect={onCopy}>
          Copy All
        </MenuItem>
        <MenuItem icon={shown ? <EyeOff /> : <Eye />} disabled={empty} onSelect={onShow}>
          {shown ? 'Hide Values' : 'Show Values'}
        </MenuItem>
      </MenuContent>
    </MenuRoot>
  )
}
