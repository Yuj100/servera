import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { api } from '@/lib/api'
import { forgetSignInProvider } from '@/lib/signIn'

export function useSignOut() {
  const qc = useQueryClient()
  const navigate = useNavigate()
  return () => {
    forgetSignInProvider()
    void api.logout().finally(() => {
      qc.clear()
      void navigate({ to: '/login', search: { redirect: undefined } })
    })
  }
}
