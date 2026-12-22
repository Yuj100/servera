import type { KeyboardEvent } from 'react'

/** Puts the caret at the start of what a line says, with the line in the middle of the view. */
export function showLine(field: HTMLTextAreaElement | null, line: number) {
  if (!field) return
  const lines = field.value.split('\n')
  const start = lines.slice(0, line - 1).reduce((n, l) => n + l.length + 1, 0) + (lines[line - 1]?.search(/\S|$/) ?? 0)
  field.focus({ preventScroll: true })
  field.setSelectionRange(start, start)
  // The coloured copy has an element for each line; the field has none.
  field.parentElement?.querySelector('pre')?.children[line - 1]?.scrollIntoView({ block: 'center', inline: 'nearest' })
}

/** The few keys a file needs: Tab and Shift-Tab move lines, Return keeps the indentation, Escape leaves. */
export function editKeys(e: KeyboardEvent<HTMLTextAreaElement>, onLeave: () => void, onSubmit: () => void) {
  const t = e.currentTarget
  const { value, selectionStart: from, selectionEnd: to } = t
  // Written through the browser, so that undo takes it back.
  const write = (text: string) => document.execCommand('insertText', false, text)
  // An empty field is left like any other.
  if (!value && (e.key === 'Escape' || e.key === 'Tab')) return
  const lineStart = value.lastIndexOf('\n', from - 1) + 1
  if (e.key === 'Escape') {
    e.preventDefault()
    e.stopPropagation()
    onLeave()
  } else if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
    e.preventDefault()
    onSubmit()
  } else if (e.key === 'Enter' && !e.nativeEvent.isComposing && !e.shiftKey) {
    const before = value.slice(lineStart, from)
    const indent = /^\s*/.exec(before)![0] + (/:\s*$/.test(before) ? '  ' : '')
    if (!indent) return
    e.preventDefault()
    write('\n' + indent)
  } else if (e.key === 'Tab') {
    e.preventDefault()
    if (from === to && !e.shiftKey) return void write('  ')
    const picked = value.slice(lineStart, to)
    const moved = e.shiftKey ? picked.replace(/^ {1,2}/gm, '') : picked.replace(/^(?=.)/gm, '  ')
    if (moved === picked) return
    t.setSelectionRange(lineStart, to)
    write(moved)
    if (from === to) t.setSelectionRange(Math.max(lineStart, from + moved.length - picked.length), Math.max(lineStart, from + moved.length - picked.length))
    else t.setSelectionRange(lineStart, lineStart + moved.length)
  }
}
