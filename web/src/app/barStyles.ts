import { cn } from '@/lib/cn'

/** What a link in Places looks like. */
export const placeLink = (current: boolean) => ({
  // The router marks links it takes for current by itself; only the exact address may count.
  activeOptions: { exact: true, includeSearch: true, explicitUndefined: true },
  'aria-current': current ? ('page' as const) : undefined,
  className: cn(
    // Where it is narrow the words give up air before one of them, or the name beside them, has to be looked for.
    'touch flex h-9 items-center rounded-full px-3 md:max-lg:px-2 text-body font-medium whitespace-nowrap transition-colors max-md:h-11 max-md:shrink-0 max-md:px-[clamp(6px,2.3vw,10px)] max-md:text-caption',
    current ? 'text-fg' : 'text-fg-muted hover:text-fg',
  ),
})

/** The way back, where there is no room for the names that lead there. */
export const backLink = 'touch flex size-9 shrink-0 items-center justify-center rounded-full transition-colors hover:bg-surface-2 [&>svg]:size-5'

const crumb = 'touch inline-flex h-9 min-w-0 items-center gap-1.5 rounded-full px-2.5 text-lead max-lg:px-1.5 transition-colors hover:bg-surface-2'
/** A name in the path that leads back to it. */
export const pathLink = cn(crumb, 'text-fg-muted hover:text-fg max-lg:hidden')
/** The name of what is open; pressing it shows what else is here. */
export const pathMenu = cn(crumb, 'font-semibold data-[state=open]:bg-surface-2')
/** The same for a name that something else comes after. */
export const pathMenuEarlier = cn(crumb, 'text-fg-muted hover:text-fg data-[state=open]:bg-surface-2 data-[state=open]:text-fg')
/** The same without anything to press: nothing else is here. */
export const pathName = 'inline-flex h-9 min-w-0 items-center gap-1.5 px-2.5 text-lead font-semibold max-lg:px-1.5'
