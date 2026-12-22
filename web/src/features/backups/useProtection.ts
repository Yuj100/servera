import { useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useEffect, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'
import { api, errorMessage, isApiError } from '@/lib/api'
import { useFlash } from '@/lib/motion'
import { keys, useBackups, useCanvas, useCreateBackup, useNodes, useProject, useChangeConfig, useRecovery } from '@/lib/queries'
import type { Backup, BackupConfig, CanvasService, ClusterNode, Deployment, RecoveryInfo, RestoreDrill, Service, ServiceConfig, UUID } from '@/lib/types'
import { serves } from '@/lib/status'
import { useIsProjectAdmin, useWorkspace } from '@/lib/workspace'
import { normalize } from '../service/normalize'
import { restoredName } from './moments'
import { restoreFailure } from './reasons'
import { imported, inSentence, isRunning, type Away, type Protection } from './words'

/** What is backed up: a database, or the volume of an app. */
export interface Subject {
  projectId: UUID
  envId: UUID
  service: Service
  config: ServiceConfig
  /** What a sentence calls it: "postgres", "uploads". */
  name: string
  isVolume: boolean
  /** Which volume it is; its service can have others. */
  volumeId?: UUID
  /** Backups are only made of what runs. */
  running: boolean
  /** Its server does not answer. */
  away?: Away
  /** Something changed that waits for a deploy. */
  markPending: () => void
}

/** Whether it runs now, or which server stopped answering: as the state of its service says (ADR 0101). */
export function useRuns({ state, deployment }: CanvasService): Pick<Subject, 'running' | 'away'> {
  const lost = state?.is === 'unknown'
  const nodes = useNodes(lost ? 30_000 : false)
  const node = lost ? nodes.data?.find((n) => n.id === deployment?.nodeId) : undefined
  return { running: serves(state) && state?.is !== 'asleep', away: lost ? { server: node?.name ?? 'Its server', since: (node as ClusterNode | undefined)?.lastSeenAt ?? null } : undefined }
}

type Restore = NonNullable<RecoveryInfo['restore']>

interface Asked {
  state: Restore
  /** When the one before it started, by which the server's word of this one is known. */
  before?: string
  /** Answers with what to say once it is done. */
  run: () => Promise<() => void>
}

/** The answer did not come through; what was asked for goes on all the same. */
const wasCut = (err: unknown) => isApiError(err) && (err.status === 0 || err.status >= 502)

/** What the role in the project lets someone do here; the server decides in the end. */
export function useMay(projectId: UUID) {
  const project = useProject(projectId)
  const { workspaces } = useWorkspace()
  const admin = useIsProjectAdmin(projectId)
  const role = workspaces.find((w) => w.id === project.data?.project.workspaceId)?.role
  return { admin, member: admin || role === 'member' }
}

const useTests = (serviceId: UUID, envId: UUID, enabled: boolean) =>
  useQuery({
    queryKey: keys.drills(serviceId, envId),
    queryFn: () => api.drills(serviceId, envId),
    enabled,
    refetchInterval: (q) => (q.state.data?.[0]?.status === 'running' ? 3000 : false),
  })

/** Tests a restore now. It is listed a moment after it was accepted, and is under way until then. */
export function useRunTest({ service, envId }: Subject) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async () => {
      const queryKey = keys.drills(service.id, envId)
      const newest = () => qc.getQueryData<RestoreDrill[]>(queryKey)?.[0]?.id
      const before = newest()
      await api.runDrill(service.id, envId)
      for (let i = 0; i < 20 && newest() === before; i++) {
        await new Promise((r) => setTimeout(r, 500))
        await qc.invalidateQueries({ queryKey })
      }
    },
  })
}

/**
 * A backup made by hand. It is in the list from the moment it is asked for, though the server lists
 * it a little later; how it ends is said by the list and by the top of the page.
 */
function useBackUp({ service, envId, volumeId }: Subject) {
  const [asked, setAsked] = useState<{ at: number; base: boolean; before: ReadonlySet<UUID> } | null>(null)
  const backups = useBackups(service.id, envId, !!asked)
  const create = useCreateBackup(service.id, envId, volumeId)
  if (asked && backups.data?.some((b) => !asked.before.has(b.id) && (!volumeId || b.volumeId === volumeId) && (b.kind === 'base') === asked.base)) setAsked(null)
  useEffect(() => {
    if (!asked) return
    const t = setTimeout(() => setAsked(null), 20_000)
    return () => clearTimeout(t)
  }, [asked])
  const take = (kind: 'logical' | 'base' = 'logical') => {
    setAsked({ at: Date.now(), base: kind === 'base', before: new Set(backups.data?.map((b) => b.id)) })
    create.mutate(kind, { onError: () => setAsked(null) })
  }
  return { backups, take, asked }
}

/** Bringing data back, in place, beside, or from elsewhere: that it runs, and how it ended. */
function useRestoring({ projectId, envId, service, name }: Subject, server: Restore | undefined) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const here = useRef(true)
  // One that this page has no answer to wait for (it was cut off, the page was loaded again, or somebody
  // else began it): the server's word of it is followed instead.
  const [followed, setFollowed] = useState<string | null>(null)
  const told = useRef<string | null>(null)
  useEffect(() => {
    here.current = true
    return () => void (here.current = false)
  }, [])

  const open = (id: UUID) => void navigate({ to: '/projects/$projectId', params: { projectId }, search: { env: envId, service: id } })
  // Asked anew: an answer already on its way may be from before it ended.
  const theirs = async () => {
    const queryKey = keys.recovery(service.id, envId)
    await qc.cancelQueries({ queryKey })
    return (await qc.fetchQuery({ queryKey, queryFn: () => api.recovery(service.id, envId), staleTime: 0 }).catch(() => undefined))?.restore
  }

  const restore = useMutation({
    mutationFn: (ask: Asked) => ask.run(),
    meta: { silent: true },
    onSuccess: (say) => {
      // What the page still knows of it may be from while it ran.
      told.current = qc.getQueryData<RecoveryInfo>(keys.recovery(service.id, envId))?.restore?.startedAt ?? null
      say()
    },
    onError: async (err, { before, state }) => {
      const what = state.kind === 'import' ? `The import into ${name}` : `The restore of ${name}`
      const now = await theirs()
      const known = now && now.startedAt !== before ? now : undefined
      if (known && !known.finishedAt && wasCut(err)) {
        setFollowed(known.startedAt)
        if (!here.current) toast.message(`${what} is still running`, { description: 'Its Backups say how it goes.' })
        return
      }
      // On its page, the top says that it failed and why.
      if (!here.current || !known?.error) toast.error(`${what} failed`, { description: restoreFailure(state.kind, errorMessage(err)).reason })
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: keys.backups(service.id, envId) })
      void qc.invalidateQueries({ queryKey: keys.recovery(service.id, envId) })
    },
  })

  if (server && !server.finishedAt && !restore.isPending && followed !== server.startedAt) setFollowed(server.startedAt)
  const over = !!followed && server?.startedAt === followed && !!server.finishedAt
  useEffect(() => {
    if (!over || !server || told.current === followed) return
    told.current = followed
    if (!server.error) toast.success(ended(server, name, service))
    void qc.invalidateQueries({ queryKey: keys.canvas(projectId, envId) })
    void qc.invalidateQueries({ queryKey: keys.backups(service.id, envId) })
  }, [over, followed, server, name, qc, projectId, envId, service])

  const start = (kind: Restore['kind'], to: string | undefined, run: Asked['run']) => {
    restore.mutate({ state: { kind, to, startedAt: new Date().toISOString() }, before: server?.startedAt, run })
    // Soon the server lists it too, with the backup it takes first.
    setTimeout(() => {
      void qc.invalidateQueries({ queryKey: keys.recovery(service.id, envId) })
      void qc.invalidateQueries({ queryKey: keys.backups(service.id, envId) })
    }, 1000)
  }
  const asked = restore.isPending ? restore.variables : undefined
  return {
    /** What runs now, by this person or another one. */
    doing: server && !server.finishedAt ? server : asked && server?.startedAt === asked.before ? asked.state : undefined,
    toBackup: (b: Backup) =>
      start('backup', b.createdAt, async () => {
        await api.restoreBackup(b.id)
        return () => void toast.success(`${name} is back to ${inSentence(b.createdAt)}`)
      }),
    toMoment: (iso: string) =>
      start('moment', iso, async () => {
        const db = await api.pointInTimeRestore(service.id, envId, { targetTime: iso, name: restoredName(service.name, iso) })
        await qc.refetchQueries({ queryKey: keys.canvas(projectId, envId) })
        return () => {
          if (here.current) return open(db.id)
          const action = { label: 'Open', onClick: () => open(db.id) }
          if (startsLast(service)) toast.message(`${db.name} is starting`, { action })
          else toast.success(`${db.name} is ready`, { action })
        }
      }),
    fromUrl: (url: string) =>
      start('import', undefined, async () => {
        const { held, doubt } = imported(await api.importData(service.id, envId, url), service.database?.engine)
        return () => {
          if (doubt) toast.warning(`The data is in ${name}, but not all as it was`, { description: doubt, duration: Infinity })
          else toast.success(`The data is in ${name}`, { description: held })
        }
      }),
  }
}

/** A PostgreSQL restored to a moment replays its log as it starts, after the server has answered. */
const startsLast = (s: Service) => s.database?.engine === 'postgres'

const ended = (r: Restore, name: string, s: Service) =>
  r.kind === 'import' ? `The data is in ${name}` : r.kind === 'backup' && r.to ? `${name} is back to ${inSentence(r.to)}` : startsLast(s) ? 'The new database is starting' : 'The new database is ready'

/** Everything a page of backups knows, and what can be done from it. */
export function useProtection(s: Subject) {
  const { backups, take, asked } = useBackUp(s)
  const recovery = useRecovery(s.service.id, s.envId)
  const tests = useTests(s.service.id, s.envId, !s.isVolume)
  const restoring = useRestoring(s, recovery.data?.restore)
  const { doing } = restoring
  const { volumeId } = s
  const list = useMemo(() => (backups.data ?? []).filter((b) => !volumeId || b.volumeId === volumeId), [backups.data, volumeId])
  const state: Protection = {
    list,
    recovery: doing ? { pitr: false, offsite: true, ...recovery.data, restore: doing } : recovery.data,
    drills: s.isVolume ? undefined : tests.data,
    config: s.config.backup,
    running: s.running,
    away: s.away,
    asked: !!asked && !asked.base,
  }
  return {
    ...restoring,
    backups,
    recovery,
    tests,
    take,
    /** When one was asked for that the server does not list yet. */
    early: asked && !asked.base ? asked.at : null,
    busy: !!asked || list.some((b) => b.kind !== 'base' && isRunning(b)),
    state,
  }
}

const PAST = 100

/**
 * What was deployed around a database: the services that use it, or, where no variable says so, the
 * project's apps. `since` is where the list ends, when a service was deployed more often than is listed.
 */
export function useDeployed({ projectId, envId, service }: Subject, enabled: boolean): { services: Array<{ name: string; deployments: Deployment[] }>; since: number; loading: boolean } {
  const canvas = useCanvas(projectId, envId)
  const apps = (canvas.data?.services ?? []).filter((s) => s.service.kind !== 'database' && s.service.id !== service.id)
  const users = new Set((canvas.data?.connections ?? []).filter((c) => c.to === service.id).map((c) => c.from))
  const around = (users.size > 0 ? apps.filter((s) => users.has(s.service.id)) : apps).slice(0, 12)
  const lists = useQueries({
    queries: around.map((s) => ({
      queryKey: keys.olderDeployments(s.service.id, envId),
      queryFn: () => api.deployments(s.service.id, envId, PAST),
      enabled,
      staleTime: 10_000,
    })),
  })
  const full = lists.map((q) => q.data ?? []).filter((d) => d.length >= PAST)
  return {
    services: around.map((s, i) => ({ name: s.service.name, deployments: lists[i].data ?? [] })),
    since: Math.max(0, ...full.map((d) => Date.parse(d[d.length - 1].createdAt))),
    loading: canvas.isPending || lists.some((q) => q.isLoading),
  }
}

/** Changes one thing about how it is backed up. It applies at once, and its row says so. */
export function useSaveBackup({ projectId, envId, service, config }: Subject) {
  const put = useChangeConfig(projectId, service.id, envId)
  const qc = useQueryClient()
  const [on, flash] = useFlash()
  const [draft, setDraft] = useState<Partial<BackupConfig>>({})
  const [last, setLast] = useState<keyof BackupConfig>()
  // The page follows what is saved; until it hears of it, it shows what was chosen.
  const [seen, setSeen] = useState(config.backup)
  if (seen !== config.backup) {
    setSeen(config.backup)
    if (!put.isPending) setDraft({})
  }
  const backup: BackupConfig = { ...config.backup, ...draft }
  return {
    backup,
    saved: (key: keyof BackupConfig) => on && last === key,
    save: (key: keyof BackupConfig, patch: Partial<BackupConfig>, then?: () => void) => {
      setDraft((d) => ({ ...d, ...patch }))
      setLast(key)
      put.mutate((now) => normalize({ ...now, backup: { ...now.backup, ...patch } }), {
        onSuccess: () => {
          flash()
          void qc.invalidateQueries({ queryKey: keys.recovery(service.id, envId) })
          then?.()
        },
        onError: () => setDraft({}),
      })
    },
  }
}

export type Saving = ReturnType<typeof useSaveBackup>
