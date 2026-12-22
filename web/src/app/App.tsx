import { QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider } from '@tanstack/react-router'
import { Toaster } from 'sonner'
import { TooltipProvider } from '@/components/ui/Tooltip'
import { onUnauthorized } from '@/lib/api'
import { forgetMe, queryClient } from './queryClient'
import { router } from './router'

/** The pages that let someone in ask who is signed in, and say themselves what a 401 means there (ADR 0043). */
const DOOR = /^\/(login|setup|invite)(\/|$)/

// A 401 anywhere else means the session ended: drop cached data and go to the login page.
onUnauthorized(() => {
  forgetMe()
  const { pathname, href } = router.state.location
  if (!DOOR.test(pathname)) {
    void router.navigate({ to: '/login', search: { redirect: href === '/' ? undefined : href } })
  }
})

export function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <TooltipProvider>
        <RouterProvider router={router} />
        <Toaster
          position="bottom-right"
          offset={{ bottom: 'var(--toasts)' }}
          mobileOffset={{ bottom: 'var(--toasts)' }}
          theme="system"
          toastOptions={{
            classNames: {
              // Over an open dialog too, a message can be pressed.
              toast: 'pointer-events-auto !bg-surface !border-0 !text-fg !shadow-float !rounded-card !text-body',
              actionButton: '!h-8 !rounded-full !px-3.5 !text-caption !font-medium !bg-surface-3 !text-fg',
              description: '!text-fg-muted',
              error: '!text-danger',
            },
          }}
        />
      </TooltipProvider>
    </QueryClientProvider>
  )
}
