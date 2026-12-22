import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { toast } from 'sonner'
import { troubleOf } from '@/features/auth/words'
import { signOut } from '@/lib/signIn'

export function useSignOut() {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const leave = () =>
    void signOut().then(
      () => {
        qc.clear()
        void navigate({ to: '/login', search: { redirect: undefined } })
      },
      // Not as if it were done: whoever sits here next would have the account.
      (err: unknown) => toast.error('You are still signed in', { id: 'sign-out', duration: 10_000, description: troubleOf(err).text, action: { label: 'Try Again', onClick: leave } }),
    )
  return leave
}
