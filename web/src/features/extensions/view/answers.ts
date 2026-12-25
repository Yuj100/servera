// What a person answers in the dialog of a button. The server checks it again and has the last word
// (internal/extui.Input); the same words here only spare them the way there.
import type { PressInput, ViewField } from '@/lib/extensions'
import { count } from '@/lib/format'

export type Draft = Record<string, string | boolean>

/** What the fields start with. */
export const draftOf = (fields: ViewField[]): Draft =>
  Object.fromEntries(fields.map((f) => [f.id, f.kind === 'switch' ? f.value === true : f.value == null || typeof f.value === 'boolean' ? '' : String(f.value)]))

const numberOf = (text: string) => Number(text.trim().replace(',', '.'))
/** Letters as the server counts them: an emoji is one. */
const letters = (text: string) => [...text].length
const MOST_LETTERS: Record<string, number> = { text: 200, lines: 10_000 }

/** What is wrong with an answer, in the server's words. */
export function wrongWith(f: ViewField, answer: string | boolean): string | undefined {
  if (typeof answer === 'boolean') return undefined
  if (!answer.trim()) return f.required ? 'Required' : undefined
  if (f.kind === 'number') {
    const n = numberOf(answer)
    if (!Number.isFinite(n)) return 'Must be a number'
    if (f.least != null && n < f.least) return `At least ${f.least}`
    if (f.most != null && n > f.most) return `At most ${f.most}`
    return undefined
  }
  if (f.kind === 'choice') return f.options?.some((o) => o.value === answer) ? undefined : 'Choose one of the list'
  const most = f.max || MOST_LETTERS[f.kind]
  return most && letters(answer) > most ? `At most ${count(most)} letters` : undefined
}

export const inputOf = (fields: ViewField[], draft: Draft): PressInput =>
  Object.fromEntries(
    fields.map((f) => {
      const answer = draft[f.id]
      if (typeof answer === 'boolean') return [f.id, answer]
      if (!answer?.trim()) return [f.id, null]
      return [f.id, f.kind === 'number' ? numberOf(answer) : answer]
    }),
  )
