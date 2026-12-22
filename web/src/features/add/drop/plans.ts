import { API_BASE, ApiError } from '@/lib/api'
import type { components } from '@/lib/openapi.gen'
import type { UUID } from '@/lib/types'

type Schemas = components['schemas']
export type Planned = Schemas['PlanResponse']
export type Variable = Planned['plan']['variables'][number]
export type Choices = Schemas['ApplyPlanRequest']
export type Applied = Schemas['AppliedPlan']

/** Where a folder was dropped: on an open project, or where projects are listed. */
export interface Place {
  projectId?: UUID
  /** The environment in view; production when none is named. */
  environmentId?: UUID
  workspaceId?: UUID
}

/** Sends a packed folder and gets its plan. Nothing is made yet. */
export function plan(body: Blob, name: string, place: Place, { onProgress, signal }: { onProgress?: (done: number) => void; signal?: AbortSignal } = {}): Promise<Planned> {
  const query = new URLSearchParams({ name })
  for (const [key, id] of Object.entries({ project: place.projectId, environment: place.projectId && place.environmentId, workspace: place.workspaceId })) {
    if (id) query.set(key, id)
  }
  return post(`/plans?${query}`, body, body.type, { onProgress, signal })
}

/** Makes everything the plan names where the folder was dropped and deploys it, or makes nothing. Twice makes it once. */
export const apply = (id: UUID, choices: Choices, place: Place): Promise<Applied> => post(`/plans/${id}/apply`, JSON.stringify({ ...choices, ...target(place, !!choices.update) }), 'application/json')

/** Where it is made; a new version goes where the plan found the one before it. */
export function target({ projectId, environmentId, workspaceId }: Place, update: boolean): Pick<Choices, 'projectId' | 'environmentId' | 'workspaceId'> {
  if (update) return {}
  return projectId ? { projectId, environmentId } : { workspaceId }
}

/** fetch() cannot tell how much of an upload has left; this can. */
function post<T>(path: string, body: Blob | string, type: string, { onProgress, signal }: { onProgress?: (done: number) => void; signal?: AbortSignal } = {}): Promise<T> {
  return new Promise((resolve, reject) => {
    const x = new XMLHttpRequest()
    x.open('POST', API_BASE + path)
    x.setRequestHeader('Content-Type', type)
    x.setRequestHeader('Accept', 'application/json')
    if (onProgress) x.upload.onprogress = (e) => onProgress(e.lengthComputable && e.total > 0 ? e.loaded / e.total : 0)
    x.onload = () => {
      let data: { error?: string; code?: string } | undefined
      try {
        data = JSON.parse(x.responseText)
      } catch {
        // a proxy answered, not Servera
      }
      if (x.status >= 200 && x.status < 300 && data) resolve(data as T)
      else reject(new ApiError(x.status, data?.error ?? `Request failed (${x.status})`, data?.code))
    }
    x.onerror = () => reject(new ApiError(0, 'Cannot reach the Servera API. Check your connection.'))
    x.onabort = () => reject(new DOMException('Stopped', 'AbortError'))
    signal?.addEventListener('abort', () => x.abort(), { once: true })
    if (signal?.aborted) return reject(new DOMException('Stopped', 'AbortError'))
    x.send(body)
  })
}
