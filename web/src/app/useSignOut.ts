import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { toast } from 'sonner'
import { troubleOf } from '@/features/auth/words'
import { signOut } from '@/lib/signIn'

/** The toast of the last refusal. The next one is a toast of its own: one that is closing takes its id with it. */
let refused: string | number | undefined

export function useSignOut() {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const leave = () =>
    void signOut().then(
      () => {
        // What they say is about the session that ended.
        toast.dismiss()
        qc.clear()
        void navigate({ to: '/login', search: { redirect: undefined } })
      },
      (err: unknown) => {
        // Not as if it were done: whoever sits here next would have the account.
        if (refused !== undefined) toast.dismiss(refused)
        refused = toast.error('You are still signed in', { duration: 10_000, description: troubleOf(err).text, action: { label: 'Try Again', onClick: leave } })
      },
    )
  return leave
}
