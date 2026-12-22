import { useEffect, useEffectEvent } from 'react'
import { isTypingTarget, overlayOpen } from './platform'

/** "/" leads to the search of the page, from anywhere on it but a field. `go` says whether there was one to go to. */
export function useSlash(go: () => boolean) {
  const onKey = useEffectEvent((e: KeyboardEvent) => {
    if (e.key !== '/' || e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey || isTypingTarget(e.target) || overlayOpen()) return
    if (go()) e.preventDefault()
  })
  useEffect(() => {
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])
}

/** To a field that can be seen, with what is in it chosen. */
export function toField(field: HTMLInputElement | null | undefined): boolean {
  if (!field?.checkVisibility() || field.closest('[inert]')) return false
  field.focus()
  field.select()
  return true
}
