import { useLocation, useNavigate, useSearch } from '@tanstack/react-router'
import { isEdge } from '@/lib/signIn'
import { useEnter } from './enter'
import { SignIn } from './SignIn'

declare module '@tanstack/history' {
  interface HistoryState {
    /** Whose account a link to the sign-in page is about: an invitation's. */
    email?: string
  }
}

/** The page to sign in on, for whoever opened the dashboard without being signed in (router.tsx). */
export function LoginPage() {
  const { redirect = '/', sso_error: refused } = useSearch({ from: '/login' })
  const navigate = useNavigate()
  const enter = useEnter()
  const invited = useLocation({ select: (l) => l.state.email })
  return (
    <SignIn
      line={
        refused && (
          <span role="alert" className="text-danger">
            {refused}
          </span>
        )
      }
      email={invited}
      redirect={redirect}
      auto={!refused}
      // The page is on its way out: whoever waits for this keeps waiting until it is gone.
      onSignedIn={() => (isEdge(redirect) ? new Promise<void>(() => window.location.assign(redirect)) : enter(redirect))}
      onElsewhere={isEdge(redirect) ? undefined : () => void navigate({ href: redirect, replace: true })}
    />
  )
}
