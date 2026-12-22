import { QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider } from '@tanstack/react-router'
import { Toaster } from 'sonner'
import { TooltipProvider } from '@/components/ui/Tooltip'
import { onUnauthorized } from '@/lib/api'
import { keys } from '@/lib/queries'
import { queryClient } from './queryClient'
import { router } from './router'

// A 401 anywhere means the session ended: drop cached data and go to the login page. The invitation
// page asks who is signed in and expects a 401 from someone who is not (ADR 0043).
onUnauthorized(() => {
  queryClient.removeQueries({ queryKey: keys.me })
  const { pathname, href } = router.state.location
  if (pathname !== '/login' && !pathname.startsWith('/invite/')) {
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
              toast: '!bg-surface !border-0 !text-fg !shadow-float !rounded-card !text-body',
              actionButton: '!h-8 !rounded-full !px-3.5 !text-caption !font-medium !bg-accent !text-accent-fg',
              description: '!text-fg-muted',
              error: '!text-danger',
            },
          }}
        />
      </TooltipProvider>
    </QueryClientProvider>
  )
}
