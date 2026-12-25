import { useEffect } from 'react'
import { FormError } from '@/components/ui/FormError'
import { QuietButton } from '../auth/AuthLayout'
import { Identity } from './Identity'
import type { Confirming } from './useConfirmed'

/**
 * What confirms a step (useConfirmed), over the buttons of its dialog: nothing where a passkey does it, since
 * the action's own button asks for that; else the password and code. And why it was refused.
 */
export function Confirm({ of }: { of: Confirming }) {
  const { passkey, challenge, prepare, leave } = of
  useEffect(() => {
    if (!passkey) return
    // Nobody asked for anything yet: that it did not come is said when the button is pressed.
    const ready = () => void prepare().catch(() => {})
    ready()
    const renew = setInterval(() => challenge.old() && document.visibilityState === 'visible' && ready(), 30_000)
    return () => clearInterval(renew)
  }, [passkey, challenge, prepare])
  useEffect(() => leave, [leave])
  return (
    <>
      {!passkey && (
        <div className={of.possible ? 'animate-expand' : undefined}>
          <Identity value={of.identity} onChange={of.type} autoFocus={of.possible || !!of.error} />
        </div>
      )}
      <FormError error={of.error} />
    </>
  )
}

/** Under those buttons: the password instead of the passkey, and back. */
export function OtherWay({ of }: { of: Confirming }) {
  if (!of.possible) return null
  return (
    <div className="-mr-1.5 -mb-1 flex justify-end">
      <QuietButton onClick={of.other}>{of.passkey ? 'Use Password Instead' : 'Use a Passkey'}</QuietButton>
    </div>
  )
}
