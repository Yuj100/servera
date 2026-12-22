import { useEffect } from 'react'
import { Button } from '@/components/ui/Button'
import { LAST_PROVIDER as LAST, TRIED_PROVIDER as TRIED, signInStartURL as startURL, useSignInOptions } from '@/lib/signIn'

/**
 * "Continue with …" for each identity provider (ADR 0065). With auto, a session that ran out goes
 * straight back to the provider it was made with, once: the provider usually signs them in without
 * a word, as before. `beside`: over a page with something typed on it, which leaving would lose, the
 * provider opens in a tab of its own that closes itself (SignedInPage).
 */
export function SignInButtons({ redirect, verb = 'Continue', auto = false, beside = false }: { redirect: string; verb?: string; auto?: boolean; beside?: boolean }) {
  const { data } = useSignInOptions()
  const providers = data?.providers ?? []
  useEffect(() => {
    if (!auto || !data) return
    const last = localStorage.getItem(LAST)
    if (!last || sessionStorage.getItem(TRIED) || !data.providers.some((p) => p.id === last)) return
    sessionStorage.setItem(TRIED, '1')
    window.location.assign(startURL(last, redirect))
  }, [auto, data, redirect])
  if (providers.length === 0) return null
  return (
    <div className="flex flex-col gap-2.5">
      {providers.map((p) => (
        <Button
          key={p.id}
          // The only way in is the main thing to do; beside a password it is the other way.
          variant={data?.providersOnly && providers.length === 1 ? 'primary' : 'secondary'}
          size="lg"
          className="w-full"
          onClick={() => {
            localStorage.setItem(LAST, p.id)
            sessionStorage.removeItem(TRIED)
            if (beside && window.open(startURL(p.id, '/signed-in'))) return
            window.location.assign(startURL(p.id, redirect))
          }}
        >
          {/* A long name takes a second line; the button keeps its height. */}
          <span className="min-w-0 leading-tight text-balance whitespace-normal">
            {verb} with {p.name}
          </span>
        </Button>
      ))}
    </div>
  )
}
