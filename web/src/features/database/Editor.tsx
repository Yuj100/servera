import { acceptCompletion, autocompletion, closeBracketsKeymap, closeCompletion, completionKeymap, completionStatus, type CompletionContext } from '@codemirror/autocomplete'
import { defaultKeymap, historyKeymap, indentWithTab } from '@codemirror/commands'
import { javascript } from '@codemirror/lang-javascript'
import { json } from '@codemirror/lang-json'
import { StreamLanguage } from '@codemirror/language'
import { mySQL, pgSQL } from '@codemirror/legacy-modes/mode/sql'
import { EditorState, Prec, StateEffect, StateField, type Extension } from '@codemirror/state'
import { Decoration, EditorView, keymap, placeholder, WidgetType, type DecorationSet } from '@codemirror/view'
import { useEffect, useImperativeHandle, useRef, type Ref } from 'react'
import { cn } from '@/lib/cn'
import { codeEditor } from '@/lib/codemirror'
import { isWhole, type Suggestions } from './suggest'

export type Language = 'postgres' | 'mysql' | 'mongo' | 'redis' | 'json' | 'text'

/** A refusal at the place it speaks of. */
export interface Mark {
  from: number
  to: number
  text: string
  more?: string
}

export interface EditorHandle {
  focus: () => void
  /** Replaces what is written, as an edit that can be taken back. */
  write: (text: string) => void
}

/**
 * The one editor of the Data place: a query, a document, a key's value. CodeMirror, loaded when it is
 * first needed; its colours are the dashboard's tokens.
 */
export default function Editor({
  label,
  language,
  start,
  caret = start.length,
  hint,
  mark,
  fill,
  className,
  suggest,
  onChange,
  onSelect,
  onRun,
  onSave,
  onEscape,
  ref,
}: {
  label: string
  language: Language
  start: string
  /** Where typing begins: at its end, unless said. */
  caret?: number
  hint?: string
  mark?: Mark
  /** As tall as the place it is in, not as its text. */
  fill?: boolean
  className?: string
  suggest?: (text: string, pos: number) => Suggestions | null
  onChange: (text: string) => void
  /** The part that is selected, or undefined when nothing is. */
  onSelect?: (range: { from: number; to: number } | undefined) => void
  onRun?: () => void
  onSave?: () => void
  onEscape?: () => void
  ref?: Ref<EditorHandle>
}) {
  const host = useRef<HTMLDivElement>(null)
  const view = useRef<EditorView | null>(null)
  // What was written, and what can be taken back, stays while another view of the place is shown.
  const kept = useRef<EditorState>(undefined)
  // The latest of what it calls, read by extensions that are made once.
  const latest = useRef({ suggest, onChange, onSelect, onRun, onSave, onEscape })
  useEffect(() => {
    latest.current = { suggest, onChange, onSelect, onRun, onSave, onEscape }
  })

  useEffect(() => {
    if (!host.current) return
    const call = (name: 'onRun' | 'onSave' | 'onEscape') => (e: EditorView) => {
      const run = latest.current[name]
      closeCompletion(e)
      run?.()
      return !!run
    }
    const v = new EditorView({
      parent: host.current,
      state: kept.current ?? EditorState.create({
        doc: start,
        selection: { anchor: Math.min(caret, start.length) },
        extensions: [
          Prec.highest(
            keymap.of([
              { key: 'Mod-Enter', run: call('onRun') },
              { key: 'Mod-s', run: call('onSave') },
              { key: 'Tab', run: acceptCompletion },
              { key: 'Escape', run: (e) => completionStatus(e.state) === null && call('onEscape')(e) },
            ]),
          ),
          languageOf(language),
          base,
          hint ? placeholder(hint) : [],
          EditorView.contentAttributes.of({ 'aria-label': label, 'aria-description': 'Escape, then Tab, leaves the editor' }),
          EditorView.updateListener.of((u) => {
            if (u.docChanged) latest.current.onChange(u.state.doc.toString())
            if (u.selectionSet || u.docChanged) {
              const { from, to } = u.state.selection.main
              latest.current.onSelect?.(from === to ? undefined : { from, to })
            }
          }),
          autocompletion({ icons: false, override: [(c) => complete(c, latest.current.suggest)] }),
        ],
      }),
    })
    view.current = v
    if (takesFocus()) v.focus()
    return () => {
      kept.current = v.state
      v.destroy()
      view.current = null
    }
    // It is made once: the text belongs to it from then on.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  useEffect(() => {
    view.current?.dispatch({ effects: setMark.of(mark) })
  }, [mark])

  useImperativeHandle(
    ref,
    () => ({
      focus: () => view.current?.focus(),
      write: (text) => {
        const v = view.current
        if (!v) return
        v.dispatch({ changes: { from: 0, to: v.state.doc.length, insert: text }, selection: { anchor: text.length }, scrollIntoView: true })
        v.focus()
      },
    }),
    [],
  )

  return <div ref={host} data-escape={onEscape ? '' : undefined} className={cn('min-h-0', fill && 'h-full [&_.cm-editor]:h-full', className)} />
}

/**
 * Whether one can write at once in an editor that comes: with a keyboard at hand, and unless the arrow
 * keys brought it. They walk on along the choices, so the focus stays with them.
 */
const takesFocus = () => window.matchMedia('(hover: hover)').matches && !document.activeElement?.matches('[role="radio"]:focus-visible')

function complete(c: CompletionContext, suggest: ((text: string, pos: number) => Suggestions | null) | undefined) {
  const found = suggest?.(c.state.doc.toString(), c.pos)
  // After a whole word Enter is a new line again, not a choice.
  if (!found || (!c.explicit && isWhole(c.state.sliceDoc(found.from, c.pos), found.options))) return null
  return {
    from: found.from,
    validFor: (typed: string) => /^[\w$]*$/.test(typed) && (c.explicit || !isWhole(typed, found.options)),
    options: found.options.map((o) => ({
      label: o.label,
      detail: o.detail,
      apply: o.apply,
      // Of two that fit, the shorter one: orders before order_items.
      boost: { column: 40, table: 20, word: 0 }[o.kind] - Math.min(o.label.length, 19),
    })),
  }
}

function languageOf(l: Language): Extension {
  if (l === 'postgres') return StreamLanguage.define(pgSQL)
  if (l === 'mysql') return StreamLanguage.define(mySQL)
  if (l === 'mongo') return javascript()
  if (l === 'json') return json()
  return []
}

// ---- a refusal in its place ------------------------------------------------------------------------

const setMark = StateEffect.define<Mark | undefined>()

class Words extends WidgetType {
  readonly mark: Mark
  constructor(mark: Mark) {
    super()
    this.mark = mark
  }
  eq(other: Words) {
    return other.mark === this.mark
  }
  toDOM() {
    const box = document.createElement('div')
    box.className = 'cm-said'
    box.append(this.mark.text)
    if (this.mark.more) {
      const more = document.createElement('span')
      more.textContent = this.mark.more
      box.append(more)
    }
    return box
  }
}

const markField = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(shown, tr) {
    // It goes with the first letter that changes.
    let next = tr.docChanged ? Decoration.none : shown
    for (const e of tr.effects) {
      if (!e.is(setMark)) continue
      const m = e.value
      const size = tr.state.doc.length
      if (!m || m.from >= m.to || m.to > size) next = Decoration.none
      else
        next = Decoration.set([
          Decoration.mark({ class: 'cm-wrong' }).range(m.from, m.to),
          Decoration.widget({ widget: new Words(m), block: true, side: 1 }).range(tr.state.doc.lineAt(m.to).to),
        ])
    }
    return next
  },
  provide: (f) => EditorView.decorations.from(f),
})

const theme = EditorView.theme({
  '&': { fontSize: '14px' },
  '.cm-scroller': { lineHeight: '1.6' },
  '.cm-content': { padding: '16px 0' },
  '.cm-line': { padding: '0 var(--editor-pad, 20px)' },
  '.cm-placeholder': { color: 'var(--fg-subtle)' },
  '.cm-wrong': { textDecoration: 'underline wavy var(--danger)', textUnderlineOffset: '4px', textDecorationSkipInk: 'none' },
  '.cm-said': { padding: '2px var(--editor-pad, 20px) 6px', fontFamily: 'var(--font-sans)', fontSize: '13px', lineHeight: '1.5', color: 'var(--danger)', whiteSpace: 'pre-line' },
  '.cm-said span': { display: 'block', color: 'var(--fg-muted)' },
  '.cm-completionDetail': { marginLeft: '12px', fontStyle: 'normal', fontSize: '12px', color: 'var(--fg-subtle)' },
})

const base: Extension = [
  codeEditor,
  EditorView.lineWrapping,
  theme,
  markField,
  keymap.of([...closeBracketsKeymap, ...defaultKeymap, ...historyKeymap, ...completionKeymap, indentWithTab]),
]
