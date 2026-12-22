import { acceptCompletion, autocompletion, closeBrackets, closeBracketsKeymap, completionKeymap, type CompletionContext } from '@codemirror/autocomplete'
import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands'
import { css } from '@codemirror/lang-css'
import { go } from '@codemirror/lang-go'
import { html } from '@codemirror/lang-html'
import { javascript } from '@codemirror/lang-javascript'
import { json } from '@codemirror/lang-json'
import { markdown } from '@codemirror/lang-markdown'
import { php } from '@codemirror/lang-php'
import { python } from '@codemirror/lang-python'
import { xml } from '@codemirror/lang-xml'
import { yaml } from '@codemirror/lang-yaml'
import { bracketMatching, HighlightStyle, indentOnInput, indentUnit, StreamLanguage, syntaxHighlighting } from '@codemirror/language'
import { toml } from '@codemirror/legacy-modes/mode/toml'
import { highlightSelectionMatches, openSearchPanel, search, searchKeymap } from '@codemirror/search'
import { Annotation, EditorState, type Extension } from '@codemirror/state'
import { drawSelection, EditorView, highlightActiveLineGutter, keymap, lineNumbers, type Panel } from '@codemirror/view'
import { tags as t } from '@lezer/highlight'
import { useEffect, useImperativeHandle, useRef, useState, type Ref } from 'react'
import { createPortal } from 'react-dom'
import { changeTo } from './draft'
import { FindBar } from './FindBar'

export interface CodeEditorHandle {
  focus: () => void
  /** Opens the search in this file. */
  find: () => void
  /** Puts the cursor at a line and column, both from 1. */
  go: (line: number, column: number) => void
}

/**
 * A function's code editor (ADR 0067): CodeMirror 6, loaded with the Code place only. Its colours are
 * the dashboard's own, and each file keeps its cursor and what can be taken back while it stays open.
 */
export function CodeEditor({
  path,
  value,
  onChange,
  variables,
  readOnly,
  ref,
}: {
  path: string
  value: string
  onChange: (path: string, value: string) => void
  /** The function's variable names, offered after process.env. or os.environ. */
  variables: string[]
  readOnly: boolean
  ref?: Ref<CodeEditorHandle>
}) {
  const host = useRef<HTMLDivElement>(null)
  const view = useRef<EditorView | null>(null)
  const states = useRef(new Map<string, EditorState>())
  const current = useRef(path)
  // Where the search is drawn while it is open. `n` counts what happened to the text since.
  const [finding, setFinding] = useState<{ view: EditorView; dom: HTMLElement; n: number } | null>(null)
  // The latest of what it calls, read by extensions made once.
  const latest = useRef({ onChange, variables })
  useEffect(() => {
    latest.current = { onChange, variables }
  })

  const findPanel = (v: EditorView): Panel => {
    const dom = document.createElement('div')
    return {
      dom,
      top: true,
      mount: () => setFinding({ view: v, dom, n: 0 }),
      update: () => setFinding((f) => f && { ...f, n: f.n + 1 }),
      destroy: () => setFinding((f) => (f?.dom === dom ? null : f)),
    }
  }

  const stateFor = (p: string, doc: string) =>
    EditorState.create({
      doc,
      extensions: [
        language(p),
        base,
        search({ top: true, createPanel: findPanel }),
        EditorView.contentAttributes.of({ 'aria-label': p, ...(readOnly ? { tabindex: '0' } : { 'aria-description': LEAVE }) }),
        readOnly ? [EditorState.readOnly.of(true), EditorView.editable.of(false)] : highlightActiveLineGutter(),
        // On a phone a line goes on below instead of out of the screen.
        window.matchMedia('(max-width: 47.99rem)').matches ? EditorView.lineWrapping : [],
        EditorView.updateListener.of((u) => {
          // A change from outside (the saved file shown again) is not an edit.
          if (u.docChanged && !u.transactions.some((tr) => tr.annotation(external))) {
            latest.current.onChange(current.current, u.state.doc.toString())
          }
        }),
        autocompletion({ icons: false, override: [(c: CompletionContext) => envCompletion(c, latest.current.variables)] }),
      ],
    })

  useEffect(() => {
    if (!host.current) return
    const v = new EditorView({ parent: host.current, state: stateFor(path, value) })
    view.current = v
    // The page may still be coming up, larger with each frame: once it is there the lines are measured
    // again, or their numbers would stand beside other lines.
    const comes = document.getAnimations().filter((a) => a.effect instanceof KeyframeEffect && a.effect.target?.contains(v.dom) && a.effect.getComputedTiming().endTime !== Infinity)
    void Promise.allSettled([document.fonts.ready, ...comes.map((a) => a.finished)]).then(() => view.current === v && v.requestMeasure())
    return () => {
      v.destroy()
      view.current = null
    }
    // The editor is made once; files and their contents are swapped in below.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // Another file: this one's state is kept, with what can be taken back, and the other's is shown.
  useEffect(() => {
    const v = view.current
    if (!v || current.current === path) return
    states.current.set(current.current, v.state)
    current.current = path
    const kept = states.current.get(path)
    v.setState(kept && kept.doc.toString() === value ? kept : stateFor(path, value))
    v.focus()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [path])

  // The file changed from outside the editor (a deploy from elsewhere, edits discarded): show it.
  useEffect(() => {
    const v = view.current
    if (!v || current.current !== path) return
    const shown = v.state.doc.toString()
    // Only what differs, so the cursor stays with its words.
    if (shown !== value) v.dispatch({ changes: changeTo(shown, value), annotations: external.of(true) })
  }, [value, path])

  useImperativeHandle(
    ref,
    () => ({
      focus: () => view.current?.focus(),
      find: () => view.current && void openSearchPanel(view.current),
      go: (n, column) => {
        const v = view.current
        if (!v) return
        const line = v.state.doc.line(Math.min(Math.max(n, 1), v.state.doc.lines))
        const at = Math.min(line.from + column - 1, line.to)
        v.dispatch({ selection: { anchor: at }, effects: EditorView.scrollIntoView(at, { y: 'center' }) })
        v.focus()
      },
    }),
    [],
  )

  return (
    <div ref={host} className="h-full min-h-0 overflow-hidden">
      {finding && createPortal(<FindBar view={finding.view} readOnly={readOnly} />, finding.dom)}
    </div>
  )
}

/** Said to who cannot see that Tab indents. */
const LEAVE = 'Escape, then Tab, leaves the editor'

/** Marks a change the editor did not make: the file as saved, shown again. */
const external = Annotation.define<boolean>()

function language(path: string): Extension {
  if (/\.(ts|tsx|mts|cts)$/.test(path)) return javascript({ typescript: true, jsx: path.endsWith('x') })
  if (/\.(js|jsx|mjs|cjs)$/.test(path)) return javascript({ jsx: path.endsWith('x') })
  if (path.endsWith('.py')) return [python(), indentUnit.of('    ')]
  if (path.endsWith('.go')) return [go(), indentUnit.of('\t')]
  if (path.endsWith('.php')) return [php(), indentUnit.of('    ')]
  if (path.endsWith('.json')) return json()
  if (/\.ya?ml$/.test(path)) return yaml()
  if (/\.(md|markdown)$/.test(path)) return markdown()
  if (/\.html?$/.test(path)) return html()
  if (path.endsWith('.css')) return css()
  if (/\.(xml|svg)$/.test(path)) return xml()
  if (path.endsWith('.toml')) return StreamLanguage.define(toml)
  return []
}

/** Variable names after process.env., Bun.env., Deno.env.get(" or os.environ. */
function envCompletion(ctx: CompletionContext, names: string[]) {
  const m = ctx.matchBefore(/(?:process\.env\.|Bun\.env\.|Deno\.env\.get\(["']|os\.environ\[["']|os\.environ\.get\(["']|os\.getenv\(["']|os\.Getenv\("|getenv\(["']|\$_ENV\[["'])\w*$/)
  if (!m || names.length === 0) return null
  const word = /\w*$/.exec(m.text)?.[0] ?? ''
  // In the order given (the function's own first), not alphabetical.
  const options = names.map((n, i) => ({ label: n, type: 'variable', boost: Math.max(-99, 99 - i) }))
  return { from: m.to - word.length, options, validFor: /^\w*$/ }
}

const highlight = HighlightStyle.define([
  { tag: [t.keyword, t.controlKeyword, t.moduleKeyword, t.operatorKeyword, t.definitionKeyword], color: 'var(--syntax-type)' },
  { tag: [t.string, t.special(t.string), t.regexp], color: 'var(--syntax-string)' },
  { tag: [t.number, t.bool, t.null, t.atom], color: 'var(--syntax-number)' },
  { tag: [t.typeName, t.className, t.namespace], color: 'var(--syntax-literal)' },
  { tag: [t.comment, t.lineComment, t.blockComment, t.docComment], color: 'var(--fg-subtle)' },
  { tag: [t.propertyName, t.attributeName], color: 'var(--fg-muted)' },
  { tag: t.definition(t.propertyName), color: 'var(--syntax-type)' }, // a YAML or TOML key
  { tag: [t.function(t.variableName), t.function(t.propertyName)], color: 'var(--fg)' },
  { tag: [t.tagName, t.heading], color: 'var(--syntax-literal)', fontWeight: '600' },
  { tag: [t.link, t.url], color: 'var(--syntax-number)' },
  { tag: t.emphasis, fontStyle: 'italic' },
  { tag: t.strong, fontWeight: '600' },
  { tag: [t.meta, t.processingInstruction], color: 'var(--fg-subtle)' },
  { tag: [t.punctuation, t.bracket, t.operator], color: 'var(--fg-muted)' },
  { tag: t.invalid, color: 'var(--danger)' },
])

const share = (percent: number) => `color-mix(in srgb, var(--fg) ${percent}%, transparent)`

// The code begins where a title does behind its way back (Closer), with the numbers in the margin.
const theme = EditorView.theme({
  '&': { height: '100%', backgroundColor: 'transparent', color: 'var(--fg)', fontSize: '13px' },
  '&.cm-focused': { outline: 'none' },
  '.cm-scroller': { fontFamily: 'var(--font-mono)', lineHeight: '1.65', overflow: 'auto' },
  '.cm-content': { padding: '4px 0 var(--foot)', caretColor: 'var(--fg)' },
  '.cm-content:focus-visible': { outline: 'none' },
  '.cm-line': { padding: '0 24px 0 0' },
  '.cm-gutters': { backgroundColor: 'var(--bg)', color: 'var(--fg-subtle)', border: 'none', paddingLeft: 'var(--code-margin)' },
  '.cm-lineNumbers .cm-gutterElement': { minWidth: '40px', padding: '0 16px 0 0' },
  '.cm-activeLineGutter': { backgroundColor: 'transparent' },
  '&.cm-focused .cm-activeLineGutter': { color: 'var(--fg)' },
  '.cm-cursor, .cm-dropCursor': { borderLeftColor: 'var(--fg)' },
  '&.cm-focused .cm-selectionBackground, .cm-selectionBackground, ::selection': { backgroundColor: `${share(16)} !important` },
  '.cm-selectionMatch': { backgroundColor: share(8) },
  '&.cm-focused .cm-matchingBracket': { backgroundColor: share(14) },
  '&.cm-focused .cm-nonmatchingBracket': { backgroundColor: 'transparent' },
  '.cm-searchMatch': { backgroundColor: share(14) },
  '.cm-searchMatch.cm-searchMatch-selected': { backgroundColor: 'color-mix(in srgb, var(--warning) 45%, transparent)' },
  '.cm-panels.cm-panels-top': { backgroundColor: 'transparent', color: 'var(--fg)', border: 'none', zIndex: '1' },
  '.cm-tooltip.cm-tooltip': { backgroundColor: 'var(--surface)', border: 'none', borderRadius: '12px', boxShadow: 'var(--shadow-float)', overflow: 'hidden' },
  '.cm-tooltip.cm-tooltip-autocomplete > ul': { fontFamily: 'var(--font-mono)', padding: '6px', maxHeight: '260px' },
  '.cm-tooltip.cm-tooltip-autocomplete > ul > li': { fontSize: '13px', lineHeight: '20px', padding: '4px 10px', borderRadius: '8px' },
  '.cm-tooltip.cm-tooltip-autocomplete > ul > li[aria-selected]': { backgroundColor: 'var(--surface-3)', color: 'var(--fg)' },
  '.cm-completionMatchedText': { textDecoration: 'none', fontWeight: '600' },
})

const base: Extension = [
  lineNumbers(),
  drawSelection(),
  history(),
  indentOnInput(),
  bracketMatching(),
  closeBrackets(),
  highlightSelectionMatches(),
  indentUnit.of('  '), // after a language's own (Python's four spaces)
  EditorState.tabSize.of(2),
  syntaxHighlighting(highlight),
  theme,
  keymap.of([{ key: 'Tab', run: acceptCompletion }, ...closeBracketsKeymap, ...defaultKeymap, ...searchKeymap, ...historyKeymap, ...completionKeymap, indentWithTab]),
]
