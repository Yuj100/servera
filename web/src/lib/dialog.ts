import { useCallback, useMemo, useState } from 'react'

export interface DialogState<T> {
  open: boolean
  /** What it is about: kept while the dialog leaves, so that it does not empty on the way. */
  item: T | undefined
  /** Its key: each opening is a new dialog, with nothing left of the one before. */
  key: number
  show: (item: T) => void
  close: () => void
}

/** Whether a dialog is open, and about what. */
export function useDialog<T = void>(): DialogState<T> {
  const [state, set] = useState<{ open: boolean; item: T | undefined; key: number }>({ open: false, item: undefined, key: 0 })
  const show = useCallback((item: T) => set((s) => ({ open: true, item, key: s.key + 1 })), [])
  const close = useCallback(() => set((s) => ({ ...s, open: false })), [])
  return useMemo(() => ({ ...state, show, close }), [state, show, close])
}
