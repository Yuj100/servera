import { useEffect } from 'react'
import { AuthLayout } from './AuthLayout'

/** The end of a sign-in in a tab of its own: it closes itself, where the browser lets it. */
export function SignedInPage() {
  useEffect(() => window.close(), [])
  return <AuthLayout title="You Are Signed In" line="You can close this tab." />
}
