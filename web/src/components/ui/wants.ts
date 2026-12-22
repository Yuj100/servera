import { createContext, useContext, useId } from 'react'

/** The part of a form that was found wanting when its button was pressed (Form.tsx). */
export const Asked = createContext<string | undefined>(undefined)

/**
 * What a part of a form still wants, in words, while it wants something. `at` goes on the element around
 * it, for the form to find it by; `said` is what to say there, once the button was pressed.
 */
export function useWants(wants: string | false | undefined): { at?: { 'data-wants': string }; said?: string } {
  const key = useId()
  const asked = useContext(Asked)
  return wants ? { at: { 'data-wants': key }, said: asked === key ? wants : undefined } : {}
}
