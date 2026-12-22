import { KeyRound } from 'lucide-react'
import { useEffect } from 'react'
import { GitHubMark } from '@/components/ServiceIcon'
import { Button } from '@/components/ui/Button'
import { LAST_PROVIDER as LAST, TRIED_PROVIDER as TRIED, signInStartURL as startURL, useSignInOptions } from '@/lib/signIn'

/**
 * "Continue with …" for each identity provider (ADR 0065). With auto, a session that ran out goes
 * straight back to the provider it was made with, once: the provider usually signs them in without
 * a word, as before.
 */
export function SignInButtons({ redirect, verb = 'Continue', auto = false }: { redirect: string; verb?: string; auto?: boolean }) {
  const options = useSignInOptions()
  const providers = options.data?.providers ?? []
  useEffect(() => {
    if (!auto || !options.data) return
    const last = localStorage.getItem(LAST)
    if (!last || sessionStorage.getItem(TRIED) || !options.data.providers.some((p) => p.id === last)) return
    sessionStorage.setItem(TRIED, '1')
    window.location.assign(startURL(last, redirect))
  }, [auto, options.data, redirect])
  if (providers.length === 0) return null
  return (
    <div className="flex flex-col gap-2.5">
      {providers.map((p) => (
        <Button
          key={p.id}
         
          className="h-10 w-full text-lead"
          icon={p.kind === 'github' ? <GitHubMark className="size-4" /> : <KeyRound className="size-4" />}
          onClick={() => {
            localStorage.setItem(LAST, p.id)
            sessionStorage.removeItem(TRIED)
            window.location.assign(startURL(p.id, redirect))
          }}
        >
          {verb} with {p.name}
        </Button>
      ))}
    </div>
  )
}

/** The line between the providers and the password form. */
export function OrDivider() {
  return (
    <div className="flex items-center gap-3 text-caption text-fg-subtle" aria-hidden>
      <span className="h-px flex-1 bg-border" />
      or
      <span className="h-px flex-1 bg-border" />
    </div>
  )
}
