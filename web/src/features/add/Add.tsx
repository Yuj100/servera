import { ArrowLeft, Plus } from 'lucide-react'
import { useCallback, useEffect, useId, useImperativeHandle, useRef, useState, type ClipboardEvent, type KeyboardEvent, type Ref } from 'react'
import { ImportRailwayDialog } from '@/features/projects/ImportRailwayDialog'
import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { useMediaQuery } from '@/lib/mediaQuery'
import { pluralize } from '@/lib/format'
import { runLine } from './dockerRun'
import { Rows } from './Rows'
import { rowId, type Item, type Step, type View } from './steps'
import { tripProblem } from './trip'
import { understand } from './understand'
import type { Place } from './useCreate'
import { useMayAdd } from './useMayAdd'
import { useWorld } from './useWorld'
import { databaseView, imageView, templateView } from './views/catalogue'
import { cronView, languageView, promptView, starterView, whenView } from './views/code'
import { composeView } from './views/compose'
import { appsView, connectView, folderView, gitView, organizationView, serverView, tokenView, unreadView } from './views/git'
import { promptItem, startView } from './views/start'
import type { World } from './world'

/** A step, what was typed in it, and the row it was left by. */
interface Frame {
  step: Step
  text: string
  /** A Compose file that was pasted or chosen: a field of one line cannot hold it. */
  file?: string
  left?: string
}

const START: Frame = { step: { at: 'start' }, text: '' }
/** Steps that begin with writing: on a touch screen the keyboard comes with them. */
const WRITTEN: Array<Step['at']> = ['organization', 'token', 'prompt']

export interface AddHandle {
  /** What Escape does here; false when there is nothing left to go back from. */
  back: () => boolean
  focus: () => void
}

interface Props {
  /** The project and environment to add to; none at home, where each choice starts a project. */
  place?: Place
  /** How a trip to GitHub went that began here. */
  trip?: string
  onDone?: () => void
  onLeave?: () => void
  className?: string
  ref?: Ref<AddHandle>
}

/**
 * Add (docs/design/experience.md): one field that takes anything, and under it the few ways to start.
 * Each choice asks one more question in the same place, until there is enough to make the thing,
 * deploy it and open it.
 */
export function Add(props: Props) {
  if (useMayAdd(props.place?.projectId)) return <Surface {...props} />
  return <p className="px-6 py-10 text-center text-lead text-fg-muted">{props.place ? 'You can look at this project, but not add to it' : 'You can look at this workspace, but not add to it'}</p>
}

function Surface({ place, trip, onDone, onLeave, className, ref }: Props) {
  const touch = useMediaQuery('(pointer: coarse)')
  const id = useId()
  const field = useRef<HTMLInputElement>(null)
  const chooser = useRef<HTMLInputElement>(null)

  // Back from GitHub it goes on with the repositories.
  const [trail, setTrail] = useState<Frame[]>(() => (trip ? [START, { step: { at: 'git', use: { for: 'app' } }, text: '' }] : [START]))
  const [way, setWay] = useState<'in' | 'out'>()
  const [picked, setPicked] = useState<string>()
  const [busy, setBusy] = useState<string>()
  const [failed, setFailed] = useState<{ id: string; text: string }>()
  const [railway, setRailway] = useState(false)
  const frame = trail[trail.length - 1]
  const said = frame.file ?? frame.text

  // Changes with every step and letter: what was asked before has nothing to say any more.
  const moment = useRef(0)
  const follow = useRef(false)
  /** Enter came before the answer did. */
  const early = useRef(false)
  const active = useRef<string | undefined>(undefined)

  const turn = useCallback(() => {
    moment.current++
    early.current = false
    follow.current = true
    setFailed(undefined)
    setBusy(undefined)
  }, [])

  const go = useCallback(
    (step: Step) => {
      turn()
      setWay('in')
      setPicked(undefined)
      setTrail((t) => [...t.slice(0, -1), { ...t[t.length - 1], left: active.current }, { step, text: '' }])
      if (!touch || WRITTEN.includes(step.at)) field.current?.focus()
    },
    [turn, touch],
  )
  const back = useCallback(() => {
    turn()
    if (trail.length > 1) {
      setWay('out')
      setPicked(trail[trail.length - 2].left)
      setTrail(trail.slice(0, -1))
    } else if (said) {
      setPicked(undefined)
      setTrail([START])
    } else return false
    if (!touch) field.current?.focus()
    return true
  }, [trail, said, turn, touch])
  const settle = useCallback(() => {
    turn()
    setWay('out')
    setPicked(undefined)
    setTrail((t) => {
      const git = t.findIndex((f) => f.step.at === 'git')
      return git < 0 ? [START, { step: { at: 'git', use: { for: 'app' } }, text: '' }] : [...t.slice(0, git), { ...t[git], text: '' }]
    })
  }, [turn])
  const write = (text: string, file?: string) => {
    turn()
    setPicked(undefined)
    setTrail((t) => [...t.slice(0, -1), { ...t[t.length - 1], text, file }])
  }

  const world = useWorld({
    step: frame.step,
    text: said,
    place,
    trip: tripProblem(trip),
    go,
    settle,
    still: () => {
      const then = moment.current
      return () => then === moment.current
    },
    chooseFile: () => chooser.current?.click(),
    railway: () => setRailway(true),
    done: onDone,
  })
  const view = viewOf(frame.step, said, world)
  const items = view.items
  const at = Math.max(0, items.findIndex((i) => i.id === picked))
  const item: Item | undefined = items[at]
  useEffect(() => {
    active.current = item?.id
  })

  const choose = async (chosen: Item) => {
    if (busy) return
    setFailed(undefined)
    active.current = chosen.id
    if (chosen.href) return void window.open(chosen.href, '_blank', 'noopener')
    const work = chosen.act?.()
    if (!(work instanceof Promise)) return
    const then = moment.current
    setBusy(chosen.id)
    try {
      await work
    } catch (err) {
      const text = errorMessage(err)
      if (then === moment.current) setFailed({ id: chosen.id, text: text.charAt(0).toUpperCase() + text.slice(1) })
    }
    if (then === moment.current) setBusy(undefined)
  }

  useEffect(() => {
    if (!early.current || !item) return
    early.current = false
    void choose(item)
  })
  // What the row in view will need is read while it is looked at.
  const { ahead } = item ?? {}
  const looked = item?.id
  const readAhead = useRef(ahead)
  useEffect(() => {
    readAhead.current = ahead
  })
  useEffect(() => {
    const t = setTimeout(() => readAhead.current?.(), 250)
    return () => clearTimeout(t)
  }, [looked])

  useImperativeHandle(ref, () => ({ back, focus: () => field.current?.focus() }), [back])

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.nativeEvent.isComposing) return
    const key = e.ctrlKey && !e.metaKey ? ({ n: 'ArrowDown', p: 'ArrowUp' }[e.key] ?? e.key) : e.key
    const move = (to: number) => {
      follow.current = true
      setPicked(items[Math.max(0, Math.min(items.length - 1, to))]?.id)
    }
    if (key === 'ArrowDown') move(e.metaKey ? items.length - 1 : (at + 1) % items.length)
    else if (key === 'ArrowUp') move(e.metaKey ? 0 : (at - 1 + items.length) % items.length)
    else if (key === 'PageDown') move(at + 9)
    else if (key === 'PageUp') move(at - 9)
    else if (key === 'Enter' && !busy) {
      if (item) void choose(item)
      else early.current = !!view.waiting
    } else if (key === 'Backspace' && !said && trail.length > 1 && !e.repeat) back()
    else if (key === 'Escape') {
      // In a dialog Escape is the dialog's to hear first (AddDialog.tsx).
      if (!back()) onLeave?.()
    } else return
    e.preventDefault()
    e.stopPropagation()
  }
  const onPaste = (e: ClipboardEvent<HTMLInputElement>) => {
    const given = e.clipboardData.getData('text').trim()
    if (!given.includes('\n')) return
    e.preventDefault()
    const [meant] = understand(given)
    if (meant?.is === 'compose' && !meant.image) return write('', given)
    const { selectionStart, selectionEnd, value } = e.currentTarget
    write(value.slice(0, selectionStart ?? undefined) + (runLine(given) ?? given.replace(/\s*\n\s*/g, ' ')) + value.slice(selectionEnd ?? undefined))
  }

  const empty = !frame.text && frame.file === undefined
  return (
    <div className={cn('relative flex flex-col', view.agent && 'ai-edge', className)}>
      <div className="flex h-16 shrink-0 items-center gap-3.5 px-5">
        {trail.length > 1 ? (
          <button type="button" aria-label="Back" onClick={back} className="-m-2 flex size-9 shrink-0 items-center justify-center rounded-full text-fg-muted transition-colors hover:bg-surface-2 hover:text-fg">
            <ArrowLeft className="size-5 stroke-[1.75]" />
          </button>
        ) : (
          <Plus aria-hidden className="size-5 shrink-0 text-fg-subtle" />
        )}
        <span className="relative flex h-full min-w-0 flex-1 items-center">
          {empty && (
            <span key={view.ask} aria-hidden className="pointer-events-none absolute inset-x-0 truncate text-title text-fg-subtle animate-label-in max-sm:text-subtitle">
              {view.ask}
            </span>
          )}
          <input
            ref={field}
            data-add
            autoFocus={!touch}
            type={view.secret ? 'password' : 'text'}
            role="combobox"
            aria-label={view.ask}
            aria-expanded
            aria-controls={id}
            aria-autocomplete="list"
            aria-activedescendant={item && rowId(id, item.id)}
            autoComplete="off"
            autoCorrect="off"
            autoCapitalize="off"
            spellCheck={false}
            enterKeyHint="go"
            value={frame.file === undefined ? frame.text : `A Compose file of ${pluralize(frame.file.trim().split('\n').length, 'line')}`}
            onChange={(e) => write(frame.file === undefined ? e.target.value : ((e.nativeEvent as InputEvent).data ?? ''))}
            onPaste={onPaste}
            onKeyDown={onKeyDown}
            className="relative h-full w-full bg-transparent text-title outline-none max-sm:text-subtitle"
          />
        </span>
      </div>
      <div className="h-[492px] max-h-(--room)">
        <div key={`${trail.length}-${frame.step.at}`} className={cn('flex h-full flex-col', way === 'in' && 'animate-closer', way === 'out' && 'animate-farther')}>
          {view.note && (
            <p role={view.note.bad ? 'alert' : 'status'} className={cn('shrink-0 pt-0.5 pr-5 pb-2.5 pl-[54px] text-body leading-relaxed', view.note.bad ? 'text-danger' : 'text-fg-muted')}>
              {view.note.text}
            </p>
          )}
          <div className="flex min-h-0 flex-1">
            <Rows
              id={id}
              label={view.ask}
              items={items}
              waiting={view.waiting}
              active={item?.id}
              lit={!touch || !!picked || !!said}
              busy={busy}
              failed={failed}
              followRef={follow}
              onPoint={setPicked}
              onChoose={(i) => void choose(i)}
              className={cn('min-w-0 flex-1', view.beside && 'sm:max-w-[46%]')}
            />
            {view.beside && <div className="min-w-0 flex-1 overflow-y-auto max-sm:hidden">{item && view.beside(item.id)}</div>}
          </div>
        </div>
      </div>
      <input
        ref={chooser}
        type="file"
        accept=".yml,.yaml"
        hidden
        onChange={(e) => {
          void e.target.files?.[0]?.text().then((text) => write('', text))
          e.target.value = ''
        }}
      />
      <ImportRailwayDialog open={railway} onOpenChange={setRailway} />
    </div>
  )
}

function viewOf(step: Step, text: string, w: World): View {
  switch (step.at) {
    case 'start':
      return startView(text, w)
    case 'git':
      return gitView(text, step, w)
    case 'apps':
      return appsView(text, step, w)
    case 'folder':
      return folderView(text, step, w)
    case 'unread':
      return unreadView(text, step, w)
    case 'connect':
      return connectView(w)
    case 'organization':
      return organizationView(text, w)
    case 'server':
      return serverView(text, step, w)
    case 'token':
      return tokenView(text, step, w)
    case 'database':
      return databaseView(text, w)
    case 'template':
      return templateView(text, w)
    case 'image':
      return imageView(text, w)
    case 'language':
      return languageView(text, step, w)
    case 'starter':
      return starterView(text, step, w)
    case 'cron':
      return cronView(text, w)
    case 'when':
      return whenView(text, step, w)
    case 'compose':
      return composeView(text, w)
    case 'prompt':
      return promptView(text, w, promptItem(text, w))
  }
}
