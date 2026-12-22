import type { KeyboardEvent } from 'react'

const STEP: Record<string, number> = { ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1 }

/**
 * Arrow keys in a group of radios made of buttons: they go to the next one and choose it, as in a
 * native group. Only the chosen one is a stop for Tab (see tabStop).
 */
export function chooseByArrow(e: KeyboardEvent<HTMLElement>) {
  const step = STEP[e.key]
  const all = [...e.currentTarget.querySelectorAll<HTMLElement>('[role=radio]:not(:disabled)')]
  const at = all.indexOf(e.target as HTMLElement)
  if (!step || at < 0) return
  e.preventDefault()
  const next = all[(at + step + all.length) % all.length]!
  next.focus()
  next.click()
}

/** The one radio of a group that Tab stops at: the chosen one, or the first while none is. */
export const tabStop = (values: string[], chosen: string | undefined, value: string): 0 | -1 => (value === (chosen !== undefined && values.includes(chosen) ? chosen : values[0]) ? 0 : -1)
