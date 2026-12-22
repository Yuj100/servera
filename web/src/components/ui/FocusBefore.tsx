import { useEffect, useState } from 'react'

/** Notes what has the focus while a dialog comes: a field in it may take it before anyone asks. */
export function FocusBefore({ note }: { note: (el: HTMLElement | null) => void }) {
  const [el] = useState(() => document.activeElement as HTMLElement | null)
  useEffect(() => {
    note(el)
  }, [note, el])
  return null
}
