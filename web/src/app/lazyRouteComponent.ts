import { lazyRouteComponent as lazy } from '@tanstack/react-router'
import { errorMessage } from '@/lib/api'

/**
 * The router reloads the window by itself when a page's part cannot be loaded. While the server is away
 * that ends on the browser's own error page; so RouteError gets the error, and waits for the server first.
 */
export const lazyRouteComponent: typeof lazy = (importer, exportName) =>
  lazy(
    () =>
      importer().catch((err: unknown) => {
        // The router knows such an error by how its message begins.
        throw new Error(`Not loaded: ${errorMessage(err)}`, { cause: err })
      }),
    exportName,
  )
