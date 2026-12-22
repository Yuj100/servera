import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useMemo } from 'react'
import { toast } from 'sonner'
import { freePlaces } from '@/features/project/canvasLayout'
import { api, errorMessage } from '@/lib/api'
import type { ServiceTab } from '@/lib/places'
import { canvasQuery, keys, projectQuery } from '@/lib/queries'
import type { CreateServiceInput, FunctionRuntime, Service, Stack, Template, UUID } from '@/lib/types'
import { codeName, freeName, imageName, randomName } from './names'
import type { Code, Job } from './steps'

/** The project and environment something is added to. */
export interface Place {
  projectId: UUID
  environmentId: UUID
  /** The environment as the address names it: none, when it is the one a project opens with. */
  env?: string
}

export type Starter = NonNullable<FunctionRuntime['starters']>[number]['key']
/** One service to make: what it is, and when it runs. */
type New = CreateServiceInput & { name: string; schedule?: string }
/** What was made; `at` is where it opens, when it is one thing. */
interface Made {
  services: Service[]
  at?: { tab?: ServiceTab; deployment?: UUID }
}

/**
 * Makes what was chosen, deploys it and opens it: in the open project, or in a new one named after it.
 * Each resolves when its page is open, and fails with what the server says when nothing was made.
 */
export function useCreate({ place, workspaceId, done }: { place?: Place; workspaceId?: UUID; done?: () => void }) {
  const qc = useQueryClient()
  const navigate = useNavigate()

  return useMemo(() => {
    const open = async ({ projectId, environmentId, env }: Place, { services, at }: Made) => {
      void qc.invalidateQueries({ queryKey: keys.projects })
      void qc.invalidateQueries({ queryKey: keys.projectCanvases(projectId), refetchType: 'none' })
      // The map has the new service before it is shown, so its page opens at once.
      await Promise.allSettled([qc.fetchQuery({ ...canvasQuery(projectId, environmentId), staleTime: 0 }), qc.ensureQueryData(projectQuery(projectId))])
      const service = services.length === 1 ? services[0] : undefined
      // Before the page: an open dialog would keep the focus from it.
      done?.()
      await navigate({ to: '/projects/$projectId', params: { projectId }, search: { env, service: service?.id, ...(service && at) } })
    }

    const put = async (projectName: string, fill: (at: Place) => Promise<Made>) => {
      if (place) return open(place, await fill(place))
      const { project, environment } = await api.createProject({ name: projectName, workspaceId })
      const made = { projectId: project.id, environmentId: environment.id }
      let filled: Made = { services: [] }
      try {
        filled = await fill(made)
      } catch (err) {
        // The project is there and empty: it opens, and the same choice can be made in it.
        toast.error(`The project was created, but adding to it failed: ${errorMessage(err)}`)
      }
      await open(made, filled)
    }

    const add = async ({ projectId, environmentId }: Place, things: New[]): Promise<Service[]> => {
      const there = place ? ((await qc.ensureQueryData(canvasQuery(projectId, environmentId))).services ?? []) : []
      const names = there.map((s) => s.service.name)
      const places = freePlaces(there, things.length)
      const made: Service[] = []
      for (const [i, { schedule, ...input }] of things.entries()) {
        const name = freeName(input.name, names)
        names.push(name)
        try {
          const service = await api.createService(projectId, { ...input, name, canvasX: places[i].x, canvasY: places[i].y })
          if (schedule) {
            const config = await api.config(service.id, environmentId)
            await api.putConfig(service.id, environmentId, { ...config, deploy: { ...config.deploy, cronSchedule: schedule } })
          }
          made.push(service)
        } catch (err) {
          // What is there already is deployed and shown; nothing is made twice by trying again.
          if (!made.length) throw err
          toast.error(`Only ${made.length} of ${things.length} services were created: ${errorMessage(err)}`)
          break
        }
      }
      return made
    }

    /** Makes them and deploys them; a deployment that cannot begin is said, and the service opens. */
    const run = (projectName: string, things: New[], tab: ServiceTab = 'deployments') =>
      put(projectName, async (at) => {
        const services = await add(at, things)
        const begun = await Promise.allSettled(services.map((s) => api.deploy(s.id, at.environmentId)))
        const failed = begun.find((b) => b.status === 'rejected')
        if (failed) toast.error(`${services.length === 1 ? services[0].name : 'Everything'} was created, but could not be deployed: ${errorMessage(failed.reason)}`)
        const first = begun[0]
        return { services, at: { tab, deployment: tab === 'deployments' && first.status === 'fulfilled' ? first.value.id : undefined } }
      })

    /** What the server deploys by itself; one service alone opens on that deployment. */
    const deploying = async ({ environmentId }: Place, services: Service[]): Promise<Made> => {
      const [first] = services.length === 1 ? await api.deployments(services[0].id, environmentId, 1).catch(() => []) : []
      return { services, at: { tab: 'deployments', deployment: first?.id } }
    }

    const fromRepo = (code: Code, schedule?: string): New => ({ name: codeName(code), source: { type: 'repo', ...code, autoDeploy: true }, schedule })
    const fromImage = (image: string, schedule?: string): New => ({ name: imageName(image), source: { type: 'image', image, autoDeploy: false }, schedule })
    const fromStarter = ({ key }: FunctionRuntime, starter: Starter, schedule?: string): New => ({
      name: { http: 'function', webhook: 'webhook', cron: 'cron' }[starter],
      source: { type: 'code', runtime: key, autoDeploy: false },
      starter,
      schedule,
    })

    return {
      repo: (code: Code) => run(codeName({ repo: code.repo }), [fromRepo(code)]),
      /** Every app of one repository, each from its own folder. */
      apps: (code: Code, folders: string[]) => run(codeName({ repo: code.repo }), folders.map((rootDir) => fromRepo({ ...code, rootDir: rootDir || undefined }))),
      image: (image: string) => run(imageName(image), [fromImage(image)]),
      job: (job: Job, schedule: string) => {
        if (job.is === 'function') return run(randomName(), [fromStarter(job.runtime, 'cron', schedule)], 'code')
        const thing = job.is === 'repo' ? fromRepo(job.code, schedule) : fromImage(job.image, schedule)
        return run(thing.name, [thing])
      },
      /** From a starter it opens on its code, which is what there is to do next. */
      function: (runtime: FunctionRuntime, starter: Starter) => run(randomName(), [fromStarter(runtime, starter)], 'code'),
      functionOf: (runtime: FunctionRuntime, code: Code) => run(codeName({ repo: code.repo }), [{ name: codeName(code), source: { type: 'code', runtime: runtime.key, ...code, autoDeploy: true } }]),
      // Databases, buckets and templates deploy themselves.
      database: ({ key, name }: Template, version?: string) => put(name, async (at) => ({ services: await add(at, [{ name, template: key, version }]) })),
      bucket: () => put('storage', async (at) => ({ services: await add(at, [{ name: 'Bucket', template: 'bucket' }]) })),
      template: ({ key, name }: Stack) => put(name, async (at) => deploying(at, await api.createStack(at.projectId, key))),
      compose: (projectName: string, content: string, values: Record<string, string>) => put(projectName, async (at) => deploying(at, await api.importCompose(at.projectId, { content, values }))),
      /** An empty service in a project; at home, an empty project. */
      empty: () => put(randomName(), async (at) => ({ services: place ? await add(at, [{ name: 'service' }]) : [] })),
    }
  }, [qc, navigate, place, workspaceId, done])
}

export type Create = ReturnType<typeof useCreate>
