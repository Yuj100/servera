import { useId, useState, type KeyboardEvent } from 'react'

/** How many suggestions a list shows at most. */
export const SHOWN = 200

/**
 * Suggestions under a field that keeps the focus: arrows choose one, Enter takes it, Escape closes the
 * list. Nothing is chosen until someone does, so what was typed is never replaced by the first match.
 */
export function useSuggest(items: string[], onPick: (s: string) => void) {
  const list = useId()
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(-1)
  const shown = open && items.length > 0
  const at = active < Math.min(items.length, SHOWN) ? active : -1
  const show = (on: boolean) => {
    setOpen(on)
    setActive(-1)
  }
  const pick = (s: string) => {
    onPick(s)
    show(false)
  }
  return {
    list,
    open: shown,
    active: at,
    setActive,
    show,
    pick,
    /** Handles the list's keys; answers true when it took the key. */
    onKeyDown: (e: KeyboardEvent): boolean => {
      const arrow = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0
      if (arrow && items.length > 0) {
        e.preventDefault()
        const n = Math.min(items.length, SHOWN)
        if (!shown) setOpen(true)
        else setActive(at < 0 && arrow < 0 ? n - 1 : (at + arrow + n) % n)
        return true
      }
      if (!shown) return false
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        show(false)
        return true
      }
      if (e.key === 'Enter' && at >= 0) {
        e.preventDefault()
        pick(items[at])
        return true
      }
      return false
    },
  }
}

/** What a field with suggestions says of itself to a screen reader. */
export const comboboxProps = (s: ReturnType<typeof useSuggest>) =>
  ({
    role: 'combobox',
    'aria-autocomplete': 'list',
    'aria-expanded': s.open,
    'aria-controls': s.open ? s.list : undefined,
    'aria-activedescendant': s.open && s.active >= 0 ? `${s.list}-${s.active}` : undefined,
  }) as const
