import { useQueryClient } from '@tanstack/react-query'
import { useNavigate, useRouter } from '@tanstack/react-router'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'
import { errorMessage, isApiError } from '@/lib/api'
import { PackError, type Dropped } from '@/lib/dropped'
import { bytes, pluralize } from '@/lib/format'
import { pack, type Packed } from '@/lib/pack'
import { canvasQuery, keys, projectQuery } from '@/lib/queries'
import { sentence } from '@/lib/sentence'
import { arrive, staying } from '../arrive'
import { apply, plan, type Applied, type Choices, type Place, type Planned } from './plans'

export type DropState =
  /** `done` is how far it is, from 0 to 1. */
  | { at: 'working'; name: string; says: string; done: number }
  | { at: 'planned'; name: string; planned: Planned; packed: Packed; place: Place }
  /** With `packed` it can be sent again (`again`); without, another folder is what helps. */
  | { at: 'failed'; name: string; problem: string; packed?: Packed; place: Place }

export interface Drop {
  /** None while nothing was dropped. */
  state?: DropState
  /** Takes what was dropped (lib/pack.ts, `dropped`) and works out what it becomes. */
  open: (what: Dropped, place: Place) => void
  /** Sends the folder again that did not arrive. */
  again: () => void
  /** Makes it, deploys it and opens it; it fails with what the server says when nothing was made. */
  deploy: (choices: Choices) => Promise<void>
  close: () => void
}

const ARCHIVE = /\.(?:zip|tar\.gz|tgz)$/i
/** What runs although it is one file. */
const PAGE = /\.html?$/i
/** The most the server takes, packed. */
const MOST = 1024 ** 3

/** One folder on its way online (docs/guides/drop-a-folder.md): read, packed, planned, deployed. */
export function useDrop(): Drop {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const { history } = useRouter()
  const [state, setState] = useState<DropState>()
  const work = useRef<AbortController>(undefined)
  useEffect(() => () => work.current?.abort(), [])

  const send = useCallback(async (packed: Packed, to: Place) => {
    const stop = (work.current = new AbortController())
    const name = packed.name
    const show = (s: DropState) => !stop.signal.aborted && setState(s)
    const size = bytes(packed.body.size)
    show({ at: 'working', name, says: `Sending ${size}`, done: 0.35 })
    try {
      const planned = await plan(packed.body, name, to, {
        signal: stop.signal,
        onProgress: (done) => show({ at: 'working', name, says: done < 1 ? `Sending ${size}` : 'Working out how it runs', done: 0.35 + done * 0.6 }),
      })
      show({ at: 'planned', name, planned, packed, place: to })
    } catch (err) {
      show({ at: 'failed', name, problem: sentence(errorMessage(err)), packed: isApiError(err) && err.status === 422 ? undefined : packed, place: to })
    }
  }, [])

  const read = useCallback(
    async (what: Dropped, place: Place) => {
      work.current?.abort()
      const stop = (work.current = new AbortController())
      const { file, folder } = what
      const packed = file && ARCHIVE.test(file.name) ? file : undefined
      const name = packed ? packed.name.replace(ARCHIVE, '') : folder?.name || (file && !PAGE.test(file.name) ? file.name : 'website')
      const show = (s: DropState) => !stop.signal.aborted && setState(s)
      show({ at: 'working', name, says: 'Reading it', done: 0 })
      try {
        if (file && !packed && !PAGE.test(file.name)) throw new PackError(`${file.name} alone does not run. Drop the folder it belongs to, or a .zip of that.`)
        let made: Packed
        if (packed) made = { name, body: new Blob([packed], { type: /zip$/i.test(packed.name) ? 'application/zip' : 'application/gzip' }), files: 0, left: [], env: {} }
        else {
          made = await pack(folder!, {
            signal: stop.signal,
            onProgress: (p) =>
              show({
                at: 'working',
                name,
                ...(p.step === 'read' ? { says: `Reading ${pluralize(p.files, 'file')}`, done: 0.05 } : { says: `Packing ${bytes(p.total)}`, done: 0.05 + (0.3 * p.done) / (p.total || 1) }),
              }),
          })
          made.name = name
        }
        if (made.body.size > MOST) throw new PackError(`Packed, it is ${bytes(made.body.size)}, and ${bytes(MOST)} is the most that can be sent. Name what the app does not need in a .gitignore.`)
        if (!stop.signal.aborted) await send(made, place)
      } catch (err) {
        show({ at: 'failed', name, problem: sentence(errorMessage(err)), place })
      }
    },
    [send],
  )
  const open = useCallback((what: Dropped, place: Place) => void read(what, place), [read])

  const reveal = useCallback(
    async ({ project, environment, services, deployments }: Applied) => {
      const projectId = project.id
      void qc.invalidateQueries({ queryKey: keys.projects })
      void qc.invalidateQueries({ queryKey: keys.projectCanvases(projectId), refetchType: 'none' })
      // The map has the new services before it is shown, so a page of one opens at once.
      await Promise.allSettled([qc.fetchQuery({ ...canvasQuery(projectId, environment.id), staleTime: 0 }), qc.ensureQueryData(projectQuery(projectId))])
      const apps = services.filter((s) => s.kind !== 'database')
      const one = apps.length === 1 ? apps[0] : undefined
      await navigate({
        to: '/projects/$projectId',
        params: { projectId },
        search: {
          env: environment.slug === 'production' ? undefined : environment.id,
          ...(one && { service: one.id, tab: 'deployments' as const, deployment: deployments.find((d) => d.serviceId === one.id)?.id }),
        },
      })
    },
    [qc, navigate],
  )

  return useMemo(
    () => ({
      state,
      open,
      again: () => {
        if (state?.at === 'failed' && state.packed) void send(state.packed, state.place)
      },
      deploy: async (choices) => {
        if (state?.at !== 'planned') return
        const { planned, packed, place: to, name } = state
        const [mine, here] = [work.current, staying(history)]
        const waited = () => !mine?.signal.aborted && here()
        let made
        try {
          made = await apply(planned.id, choices, to).catch(async (err: unknown) => {
            // It lay here for more than an hour, or the server was set up anew: send the folder again.
            if (!isApiError(err) || err.status !== 404) throw err
            return apply((await plan(packed.body, packed.name, to)).id, choices, to)
          })
        } catch (err) {
          if (waited()) throw err
          toast.error(`${name} was not deployed: ${errorMessage(err)}`)
          return
        }
        const { project, updated } = made
        await arrive(waited(), to.projectId ? name : project.name, () => reveal(made), undefined, updated ? 'is deploying' : undefined)
        // Another folder may have been dropped meanwhile.
        if (work.current === mine) setState(undefined)
      },
      close: () => {
        work.current?.abort()
        setState(undefined)
      },
    }),
    [state, open, send, reveal, history],
  )
}
