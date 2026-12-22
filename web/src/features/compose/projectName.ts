import type { ComposePlan } from '@/lib/types'

/** Folders that say where a file is kept, not what it is. */
const PLACES = /^(main|master|develop|trunk|head|blob|raw|refs|heads|tree|docker|compose|deploy|deployment|examples?|self-?host(ed|ing)?|hosting|install|infra|config|src|public|static|files|download)$/i

/** Names a service has in any file. */
const ANY = /^(app|application|web|website|www|site|server|service|main|frontend|backend|api|client)$/i

/**
 * What a new project is called when nobody says: the file's own name for itself, else the folder it
 * was fetched from, else its first app, by its image when it is only called "web".
 */
export function projectName(content: string, link: string | undefined, plan: ComposePlan): string {
  const own = /^name:\s*["']?([^"'#\s$][^"'#\n$]*?)["']?\s*(?:#.*)?$/m.exec(content)?.[1]
  if (own) return own
  if (link) {
    const folders = new URL(link).pathname.split('/').slice(1, -1).map(decodeURIComponent)
    // The nearest folder that says something; on a code host the first is its owner.
    const found = folders.slice(folders.length > 1 ? 1 : 0).findLast((f) => f && !PLACES.test(f) && !/^v?\d/.test(f))
    if (found) return found
  }
  const app = plan.services.find((s) => !s.managed && !s.database) ?? plan.services[0]
  if (!app) return 'compose'
  const image = app.image?.split('/').at(-1)?.split(/[:@]/)[0]
  return app.title || (image && !app.build && ANY.test(app.name) ? image : app.name)
}
