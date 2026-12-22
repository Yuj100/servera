import { useEffect } from 'react'

/** The browser tab's title: what is open, then what it is in. "api · Storefront" is found among twenty tabs. */
export function usePageTitle(...parts: Array<string | undefined>) {
  const title = [...parts.filter(Boolean), 'Servera'].slice(0, 3).join(' · ')
  useEffect(() => {
    document.title = title
  }, [title])
}
