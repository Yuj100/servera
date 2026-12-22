// The words for states, shared with the server, the CLI and the apps: words.json is a copy of
// internal/words/words.json (scripts/sync-words.sh), and a Go test fails when they differ.
import words from './words.json'

export type Tone = 'success' | 'warning' | 'danger' | 'neutral'

export interface Word {
  label: string
  tone: Tone
  /** Work is under way: its dot moves. */
  busy: boolean
}

type Raw = { label: string; tone: string; busy?: boolean }

const word = (w: Raw): Word => ({ label: w.label, tone: w.tone as Tone, busy: w.busy ?? false })
const read = (all: Record<string, Raw>): Record<string, Word> => Object.fromEntries(Object.entries(all).map(([k, w]) => [k, word(w)]))

export const serviceWords = read(words.service)
export const deploymentWords = read(words.deployment)
export const rankWords = read(words.rank)
export const lastFailedWord = word(words.lastFailed)
export const lastHeldWord = word(words.lastHeld)

/** The state of the one list: "All fine", "2 need you", "Cannot check". */
export function needsWord(state: 'fine' | 'needs' | 'unknown', count: number, broken: boolean): Word {
  if (state !== 'needs') return word(words.needs[state])
  const w = word(count === 1 ? words.needs.one : words.needs.many)
  return { ...w, label: w.label.replace('{n}', String(count)), tone: broken ? 'danger' : 'warning' }
}
