import * as RD from '@radix-ui/react-dialog'
import { useQueryClient } from '@tanstack/react-query'
import { useLocation } from '@tanstack/react-router'
import { useEffect, useRef, useState } from 'react'
import { FocusBefore } from '@/components/ui/FocusBefore'
import { readMe } from '@/features/auth/enter'
import { SignIn } from '@/features/auth/SignIn'
import { giveFocusBack } from '@/lib/focus'
import { keys } from '@/lib/queries'
import { hasSessionEnded, holdsSomething, pageStands, resumeSession, startAnew, useSessionEnded } from '@/lib/session'
import type { Me } from '@/lib/types'

/**
 * The sign-in over a page whose session ended (lib/session.ts). The page waits under it, whole and out of
 * sight; its own person finds it as it was, and anybody else a new one.
 */
export function SignInAgain() {
  const ended = useSessionEnded()
  const before = useRef<HTMLElement | null>(null)
  useEffect(pageStands, [])
  useEffect(() => {
    // Nobody left the field that the sign-in took the focus from: what is half typed in it is not saved for
    // that, and what it stands in stays open.
    const over = (el: EventTarget | null) => el instanceof Element && !!el.closest('[data-sign-in]')
    const hush = (e: FocusEvent) => {
      if (hasSessionEnded() && (e.type === 'focusin' ? over(e.target) && !over(e.relatedTarget) : !over(e.target))) e.stopImmediatePropagation()
    }
    window.addEventListener('focusout', hush, true)
    window.addEventListener('focusin', hush, true)
    return () => {
      window.removeEventListener('focusout', hush, true)
      window.removeEventListener('focusin', hush, true)
    }
  }, [])
  return (
    <RD.Root open={ended}>
      <RD.Portal>
        <RD.Content
          data-sign-in=""
          aria-describedby={undefined}
          className="fixed inset-0 z-50 overflow-y-auto bg-bg outline-none data-[state=closed]:animate-fade-out data-[state=open]:animate-fade-in"
          // Its own fields take the focus.
          onOpenAutoFocus={(e) => e.preventDefault()}
          onCloseAutoFocus={(e) => {
            e.preventDefault()
            if (before.current && before.current !== document.body) giveFocusBack(before.current)
          }}
          // No key and nothing pasted reaches the page under it.
          onKeyDown={(e) => e.stopPropagation()}
          onPaste={(e) => e.stopPropagation()}
        >
          <FocusBefore note={(el) => (before.current = el)} />
          <RD.Title className="sr-only">Your session ended</RD.Title>
          <Again />
        </RD.Content>
      </RD.Portal>
    </RD.Root>
  )
}

function Again() {
  const qc = useQueryClient()
  const [was] = useState(() => ({
    me: qc.getQueryData<Me>(keys.me),
    title: document.title,
    href: window.location.href,
    // What was pressed waits here too.
    holds: holdsSomething() || qc.isMutating() > 0,
  }))
  const here = useLocation({ select: (l) => l.href })
  useEffect(
    () => () => {
      // The browser's Back led to another page under this, which has named itself.
      if (window.location.href === was.href) document.title = was.title
    },
    [was],
  )

  const goOn = (me: Me) => {
    if (me.user.id !== was.me?.user.id) return startAnew()
    qc.setQueryData(keys.me, me)
    resumeSession()
    // What was asked for meanwhile is on its way again already.
    void qc.invalidateQueries({ fetchStatus: 'idle' })
  }
  return (
    <SignIn
      line="Your session ended."
      email={was.me?.user.email}
      redirect={here}
      auto={!was.holds}
      beside={was.holds}
      onSignedIn={async () => {
        goOn(await readMe(qc))
        // The button works until this is gone.
        return new Promise<void>(() => {})
      }}
      onElsewhere={goOn}
    />
  )
}
