import { createContext, useContext, type AriaAttributes } from 'react'

/** The line under a field, by the field it is about: read out with it. */
export const Line = createContext<{ of: string; id: string; wrong: boolean } | undefined>(undefined)

export function useLine(rest: { id?: string; 'aria-invalid'?: AriaAttributes['aria-invalid'] }) {
  const line = useContext(Line)
  const mine = line && line.of === rest.id ? line : undefined
  return { 'aria-describedby': mine?.id, 'aria-invalid': rest['aria-invalid'] || mine?.wrong || undefined }
}
