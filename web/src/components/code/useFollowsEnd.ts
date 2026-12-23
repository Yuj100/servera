import { useLayoutEffect, type RefObject } from 'react'

/**
 * Keeps the end of the text in sight while it is typed there. A browser brings the caret into view
 * before the field has grown by what was typed, so at the end of a full box it would stay behind.
 */
export function useFollowsEnd(box: RefObject<HTMLElement | null>, value: string) {
  useLayoutEffect(() => {
    const around = box.current
    const el = document.activeElement
    if (!(el instanceof HTMLTextAreaElement) || !around?.contains(el)) return
    if (el.selectionStart !== el.selectionEnd || el.selectionEnd !== el.value.length) return
    around.scrollTo(around.scrollWidth, around.scrollHeight)
  }, [box, value])
}
