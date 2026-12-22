import { useSyncExternalStore } from 'react'
import type { CodeFile } from '@/lib/types'

/*
 * What was written in the editor and is not deployed: the edited files by path, a removed one null.
 */
export type Edits = Record<string, string | null>

// ---- the files with their edits -------------------------------------------------------------------

const ENTRIES = ['index.ts', 'index.tsx', 'index.js', 'index.mjs', 'main.ts', 'main.js', 'main.py', 'main.go', 'index.php']

/** The file a function starts from (ADR 0067). */
export const entryOf = (files: CodeFile[]): string | undefined => files.find((f) => ENTRIES.includes(f.path))?.path

/** The files as they will be, the one it starts from first and the others by name. */
export function withEdits(saved: CodeFile[], edits: Edits): CodeFile[] {
  const all = new Map<string, string | null>(saved.map((f) => [f.path, f.content]))
  for (const [path, content] of Object.entries(edits)) all.set(path, content)
  const files = [...all].flatMap(([path, content]) => (content === null ? [] : [{ path, content }]))
  const entry = entryOf(files)
  return files.sort((a, b) => Number(b.path === entry) - Number(a.path === entry) || a.path.localeCompare(b.path))
}

/** The edits that change something: one that was taken back, by hand or by a save, is none. */
export function realEdits(saved: CodeFile[], edits: Edits): Edits {
  const before = new Map(saved.map((f) => [f.path, f.content]))
  return Object.fromEntries(Object.entries(edits).filter(([path, content]) => (content === null ? before.has(path) : content !== before.get(path))))
}

/** The one change that makes `after` of `before`: what they begin and end with alike is left alone. */
export function changeTo(before: string, after: string): { from: number; to: number; insert: string } {
  const most = Math.min(before.length, after.length)
  let from = 0
  while (from < most && before[from] === after[from]) from++
  let end = 0
  while (end < most - from && before[before.length - 1 - end] === after[after.length - 1 - end]) end++
  return { from, to: before.length - end, insert: after.slice(from, after.length - end) }
}

/** Why a function cannot have a file of this name (internal/codebundle), or ''. */
export function pathProblem(path: string, taken: string[]): string {
  const parts = path.split('/')
  const lower = path.toLowerCase()
  if (taken.some((t) => t.toLowerCase() === lower)) return 'There is a file with this name.'
  if (taken.some((t) => t.toLowerCase().startsWith(`${lower}/`) || lower.startsWith(`${t.toLowerCase()}/`))) return 'A file and a folder cannot have the same name.'
  if (parts.length > 4) return 'At most three folders deep.'
  return parts.every((p) => /^[A-Za-z0-9_][A-Za-z0-9._-]{0,99}$/.test(p)) ? '' : 'Use letters, digits, dots, dashes and underscores.'
}

// ---- kept while the window is open ----------------------------------------------------------------

const drafts = new Map<string, Edits>()
const heard = new Set<() => void>()
const none: Edits = {}
const ask = (e: BeforeUnloadEvent) => e.preventDefault()

export const draftOf = (key: string): Edits => drafts.get(key) ?? none

/** Leaving for the logs does not cost what was written, and closing the window asks first. */
export function setDraft(key: string, edits: Edits) {
  if (Object.keys(edits).length > 0) drafts.set(key, edits)
  else drafts.delete(key)
  if (drafts.size > 0) window.addEventListener('beforeunload', ask)
  else window.removeEventListener('beforeunload', ask)
  heard.forEach((f) => f())
}

export const useDraft = (key: string): Edits =>
  useSyncExternalStore(
    (f) => {
      heard.add(f)
      return () => heard.delete(f)
    },
    () => draftOf(key),
  )
