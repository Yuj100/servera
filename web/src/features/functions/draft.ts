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

export interface DiffLine {
  is: 'same' | 'theirs' | 'mine' | 'gap'
  text: string
}

/** What differs between two texts, with a line or two around it; what is alike in between is left out. */
export function linesBetween(theirs: string, mine: string, around = 2): DiffLine[] {
  const [a, b] = [theirs.split('\n'), mine.split('\n')]
  // The longest run of lines both have, from every place on. Two long files are compared where they differ only.
  let from = 0
  while (from < a.length && from < b.length && a[from] === b[from]) from++
  let end = 0
  while (end < Math.min(a.length, b.length) - from && a[a.length - 1 - end] === b[b.length - 1 - end]) end++
  const [x, y] = [a.slice(from, a.length - end), b.slice(from, b.length - end)]
  const all: DiffLine[] = a.slice(0, from).map((text) => ({ is: 'same', text }))
  if (x.length * y.length > 4_000_000) {
    all.push(...x.map((text) => ({ is: 'theirs' as const, text })), ...y.map((text) => ({ is: 'mine' as const, text })))
  } else {
    const run = Array.from({ length: x.length + 1 }, () => new Uint32Array(y.length + 1))
    for (let i = x.length - 1; i >= 0; i--) for (let j = y.length - 1; j >= 0; j--) run[i][j] = x[i] === y[j] ? run[i + 1][j + 1] + 1 : Math.max(run[i + 1][j], run[i][j + 1])
    for (let i = 0, j = 0; i < x.length || j < y.length; ) {
      if (i < x.length && j < y.length && x[i] === y[j]) {
        all.push({ is: 'same', text: x[i++] })
        j++
      } else if (i < x.length && (j === y.length || run[i + 1][j] >= run[i][j + 1])) all.push({ is: 'theirs', text: x[i++] })
      else all.push({ is: 'mine', text: y[j++] })
    }
  }
  all.push(...a.slice(a.length - end).map((text) => ({ is: 'same' as const, text })))
  const near = (i: number) => all.slice(Math.max(0, i - around), i + around + 1).some((l) => l.is !== 'same')
  return all.flatMap((l, i): DiffLine[] => (near(i) ? [l] : i > 0 && near(i - 1) && all.slice(i).some((m) => m.is !== 'same') ? [{ is: 'gap', text: '…' }] : []))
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

// What a draft was made from. It outlives a discard, which can be put back.
const bases = new Map<string, Code>()
export type Code = { bundle: string; files: CodeFile[] }

export const baseOf = (key: string): Code | undefined => bases.get(key)

/** The code the edits belong to from now on: what they began with, or what was saved since and does not touch them. */
export function setBase(key: string, { bundle, files }: Code) {
  bases.set(key, { bundle, files })
  heard.forEach((f) => f())
}

/** The edited files somebody else saved too, since the edits began: deployed as they are, theirs would be gone. */
export function clashesOf(base: Code | undefined, stored: Code, edits: Edits): string[] {
  if (!base || base.bundle === stored.bundle) return []
  const at = (files: CodeFile[], path: string) => files.find((f) => f.path === path)?.content
  return Object.keys(realEdits(stored.files, edits))
    .filter((path) => at(base.files, path) !== at(stored.files, path))
    .sort()
}

export const useBase = (key: string): Code | undefined =>
  useSyncExternalStore(
    (f) => {
      heard.add(f)
      return () => heard.delete(f)
    },
    () => baseOf(key),
  )

export const useDraft = (key: string): Edits =>
  useSyncExternalStore(
    (f) => {
      heard.add(f)
      return () => heard.delete(f)
    },
    () => draftOf(key),
  )
