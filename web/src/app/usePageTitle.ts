import { useEffect } from 'react'

/** The browser tab's title: the place, then what it is of, then what that is in. "Logs · api · Storefront" is found among twenty tabs. */
export function usePageTitle(...parts: Array<string | undefined>) {
  const named = parts.filter(Boolean)
  // "Sign In to Servera" has said it.
  const title = (named[0]?.endsWith('Servera') ? named : [...named, 'Servera']).slice(0, 3).join(' · ')
  useEffect(() => {
    document.title = title
  }, [title])
}
