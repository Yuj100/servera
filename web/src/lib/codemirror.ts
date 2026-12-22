// What every code editor of the dashboard has, so code reads the same in a query and in a function.
import { closeBrackets } from '@codemirror/autocomplete'
import { history } from '@codemirror/commands'
import { bracketMatching, HighlightStyle, indentOnInput, indentUnit, syntaxHighlighting } from '@codemirror/language'
import { EditorState, type Extension } from '@codemirror/state'
import { drawSelection, EditorView } from '@codemirror/view'
import { tags as t } from '@lezer/highlight'

const highlight = HighlightStyle.define([
  { tag: [t.keyword, t.controlKeyword, t.moduleKeyword, t.operatorKeyword, t.definitionKeyword], color: 'var(--syntax-type)' },
  { tag: [t.string, t.special(t.string), t.regexp], color: 'var(--syntax-string)' },
  { tag: [t.number, t.bool, t.null, t.atom], color: 'var(--syntax-number)' },
  { tag: [t.typeName, t.className, t.namespace, t.standard(t.name)], color: 'var(--syntax-literal)' },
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

/** A share of the text's colour, over whatever lies behind. */
export const share = (percent: number) => `color-mix(in srgb, var(--fg) ${percent}%, transparent)`

const theme = EditorView.theme({
  '&': { backgroundColor: 'transparent', color: 'var(--fg)' },
  '&.cm-focused': { outline: 'none' },
  '.cm-scroller': { fontFamily: 'var(--font-mono)', overflow: 'auto' },
  '.cm-content': { caretColor: 'var(--fg)' },
  '.cm-cursor, .cm-dropCursor': { borderLeftColor: 'var(--fg)' },
  '&.cm-focused .cm-selectionBackground, .cm-selectionBackground, ::selection': { backgroundColor: `${share(16)} !important` },
  '&.cm-focused .cm-matchingBracket': { backgroundColor: share(14) },
  '&.cm-focused .cm-nonmatchingBracket': { backgroundColor: 'transparent' },
  '.cm-tooltip.cm-tooltip': { backgroundColor: 'var(--surface)', border: 'none', borderRadius: '12px', boxShadow: 'var(--shadow-float)', overflow: 'hidden' },
  '.cm-tooltip.cm-tooltip-autocomplete > ul': { fontFamily: 'var(--font-mono)', padding: '6px', maxHeight: '260px' },
  '.cm-tooltip.cm-tooltip-autocomplete > ul > li': { fontSize: '13px', lineHeight: '20px', padding: '4px 10px', borderRadius: '8px' },
  '.cm-tooltip.cm-tooltip-autocomplete > ul > li[aria-selected]': { backgroundColor: 'var(--surface-3)', color: 'var(--fg)' },
  '.cm-completionMatchedText': { textDecoration: 'none', fontWeight: '600' },
})

/** Its colours, and what typing does in it. An editor adds its size, its margins and its keys. */
export const codeEditor: Extension = [
  drawSelection(),
  history(),
  indentOnInput(),
  bracketMatching(),
  closeBrackets(),
  indentUnit.of('  '), // after a language's own (Python's four spaces)
  EditorState.tabSize.of(2),
  syntaxHighlighting(highlight),
  theme,
]
