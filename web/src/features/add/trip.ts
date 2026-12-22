// Connecting GitHub leaves the dashboard. Where Add was is kept for the way back, which always leads to
// /new?github=… (internal/server/github.go): from there it goes on in the project it was left in.
const KEY = 'servera.add.trip'

interface Trip {
  projectId?: string
  /** It was left from the dialog, and not from the map of an empty project. */
  dialog?: boolean
  /** How it went, once it is over. */
  result?: string
}

function read(): Trip {
  try {
    return JSON.parse(sessionStorage.getItem(KEY) ?? '{}') as Trip
  } catch {
    return {}
  }
}
const note = (trip: Trip) => sessionStorage.setItem(KEY, JSON.stringify(trip))

export const beginTrip = (from: Omit<Trip, 'result'>) => note(from)

/** Notes how the trip went; the project it began in, when it began in one. */
export function endTrip(result: string): string | undefined {
  const trip = read()
  if (trip.projectId) note({ ...trip, result })
  else forgetTrip()
  return trip.projectId
}

/** How a trip from this project's dialog, or from its empty map, went; none before it is over. */
export function tripFrom(projectId: string, where: 'dialog' | 'map'): string | undefined {
  const { projectId: from, dialog, result } = read()
  return from === projectId && !!dialog === (where === 'dialog') ? result : undefined
}

/** How it went is told once. */
export const forgetTrip = () => sessionStorage.removeItem(KEY)

/** What to say about a trip that did not end well. */
export function tripProblem(result: string | undefined): string | undefined {
  if (result === 'error') return 'GitHub did not finish connecting. Try again.'
  if (result === 'invalid-state') return 'That link from GitHub has expired. Start again here.'
  return undefined
}

/** GitHub makes an app from a form that is sent to it, not from an address that is opened. */
export function sendManifest(url: string, manifest: unknown) {
  const form = Object.assign(document.createElement('form'), { method: 'POST', action: url })
  form.append(Object.assign(document.createElement('input'), { type: 'hidden', name: 'manifest', value: JSON.stringify(manifest) }))
  document.body.append(form)
  form.submit()
}
