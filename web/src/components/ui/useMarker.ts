import { useLayoutEffect, useRef } from 'react'

const CURRENT = '[aria-current="page"], [data-state="active"], [aria-pressed="true"], [aria-checked="true"], [aria-selected="true"]'

/**
 * One marker for a row of tabs or segments: it is measured from the current one and travels to the
 * next (experience.md, "Motion"). The row holds the marker as an element with `data-marker`, and
 * anything in it that says it is the current one is followed, whoever changes it.
 */
export function useMarker<T extends HTMLElement>() {
  const ref = useRef<T>(null)
  useLayoutEffect(() => {
    const row = ref.current
    const marker = row?.querySelector<HTMLElement>(':scope > [data-marker]')
    if (!row || !marker) return
    let placed = false
    const place = () => {
      const on = row.querySelector<HTMLElement>(CURRENT)
      marker.style.opacity = on ? '1' : '0'
      if (!on) return void (placed = false)
      // It appears where it belongs and travels only from one to another.
      marker.style.transitionProperty = placed ? 'translate, width, opacity' : 'none'
      const x = on.getBoundingClientRect().left - row.getBoundingClientRect().left + row.scrollLeft - row.clientLeft
      marker.style.translate = `${x}px 0`
      marker.style.width = `${on.getBoundingClientRect().width}px`
      placed = placed || row.offsetWidth > 0
    }
    place()
    const changed = new MutationObserver(place)
    changed.observe(row, { subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: ['aria-current', 'data-state', 'aria-pressed', 'aria-checked', 'aria-selected'] })
    const resized = new ResizeObserver(() => {
      placed = false
      place()
    })
    resized.observe(row)
    return () => {
      changed.disconnect()
      resized.disconnect()
    }
  }, [])
  return ref
}
