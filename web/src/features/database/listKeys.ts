import type { KeyboardEvent } from 'react'

/**
 * A list of names with a field to find in it: the arrows go from one to the next, and Enter in the
 * field opens the first. With `follow`, what the arrows reach opens as well.
 */
export function listKeys(e: KeyboardEvent<HTMLElement>, names: string, follow = false) {
  const at = e.target as HTMLElement
  const field = e.currentTarget.querySelector('input')
  const all = [...e.currentTarget.querySelectorAll<HTMLElement>(names)]
  if (e.key === 'Enter' && at === field) all[0]?.click()
  else if (e.key === 'ArrowDown' || (e.key === 'ArrowUp' && at !== field)) {
    const i = all.indexOf(at) + (e.key === 'ArrowDown' ? 1 : -1)
    if (i < 0) field?.focus()
    all[i]?.focus()
    if (follow) all[i]?.click()
  } else return
  e.preventDefault()
}
