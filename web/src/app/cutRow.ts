/**
 * For the `ref` of a list: one that is longer than its room ends in the middle of a row, never after a
 * whole one. That is how it says that it goes on. The rows are of different heights, so the room is cut
 * to fit them. The list has to be positioned, so that its rows are measured from its top.
 */
export function cutRow(list: HTMLElement | null) {
  if (!list) return
  const cut = () => {
    list.style.maxHeight = ''
    const room = list.clientHeight
    if (list.scrollHeight <= room) return
    const last = middleBefore(
      [...list.children].map((row) => ({ top: (row as HTMLElement).offsetTop, height: (row as HTMLElement).offsetHeight })),
      room,
    )
    if (last) list.style.maxHeight = `${last}px`
  }
  // A menu knows its room only once it has its place. The second cut finds the same, so this comes to rest.
  const size = new ResizeObserver(cut)
  size.observe(list)
  const rows = new MutationObserver(cut)
  rows.observe(list, { childList: true, subtree: true, characterData: true })
  window.addEventListener('resize', cut)
  return () => {
    size.disconnect()
    rows.disconnect()
    window.removeEventListener('resize', cut)
  }
}

/** The middle of the last row whose middle is within the room. */
export const middleBefore = (rows: { top: number; height: number }[], room: number) => rows.map((r) => Math.round(r.top + r.height / 2)).findLast((m) => m <= room)
