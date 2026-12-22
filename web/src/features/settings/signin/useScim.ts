import { useMutation } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '@/lib/api'
import type { SignInProvider } from '@/lib/types'

export type ScimAsk = 'token' | 'off'

type Made = Awaited<ReturnType<typeof api.createScimToken>> & { name: string }

/**
 * SCIM (ADR 0073): the provider adds people, switches them off and keeps their groups, with a token
 * that is shown once. Turning it on needs no question: nothing happens until the provider has both.
 */
export function useScim(onChanged: () => void) {
  const [asking, setAsking] = useState<{ provider: SignInProvider; ask: ScimAsk }>()
  const [made, setMade] = useState<Made>()
  const change = useMutation({
    mutationFn: async ({ provider, on }: { provider: SignInProvider; on: boolean }) => (on ? api.createScimToken(provider.id) : void (await api.deleteScimToken(provider.id))),
    onSuccess: (given, { provider }) => {
      setAsking(undefined)
      if (given) setMade({ ...given, name: provider.name })
      onChanged()
    },
  })
  return { asking, made, change, ask: setAsking, forget: () => setMade(undefined) }
}
