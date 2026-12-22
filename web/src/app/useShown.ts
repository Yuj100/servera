import { useRouterState } from '@tanstack/react-router'

/**
 * Where the page that is shown is. The address changes at the press, and its page is there a moment
 * later: what frames the page follows the page, so that both change in the same frame.
 */
export function useShown() {
  const pathname = useRouterState({ select: (s) => s.matches.at(-1)?.pathname ?? s.location.pathname })
  const search: object = useRouterState({ select: (s) => s.matches.at(-1)?.search ?? s.location.search })
  return { pathname, search }
}
