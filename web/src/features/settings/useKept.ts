import { useState } from 'react'

/** What a dialog is about, kept while the dialog leaves: it closes with the words it had. */
export function useKept<T>(value: T | undefined): T | undefined {
  const [kept, setKept] = useState(value)
  if (value !== undefined && value !== kept) setKept(value)
  return value ?? kept
}

/** How far a dialog has come (a kind that was picked, a token that was made), forgotten when it opens again. */
export function useProgress<T>(open: boolean): [T | undefined, (value: T | undefined) => void] {
  const [value, setValue] = useState<T>()
  const [wasOpen, setWasOpen] = useState(open)
  if (open !== wasOpen) {
    setWasOpen(open)
    if (open) setValue(undefined)
  }
  return [value, setValue]
}
