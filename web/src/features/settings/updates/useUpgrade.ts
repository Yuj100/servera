import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { api } from '@/lib/api'
import { keys, versionQuery } from '@/lib/queries'
import { isRelease, justUpgraded, reloads, same, underWay } from '@/lib/upgrade'
import { useFailure } from '@/lib/useFailure'

/** The version this dashboard was loaded with; another one answering means Servera was upgraded. */
let loaded: string | undefined

/** Loads the dashboard of the version that answers. */
function loadItsOwn() {
  const key = 'servera.reloads'
  try {
    const times = reloads(sessionStorage.getItem(key))
    if (!times) return
    sessionStorage.setItem(key, times.join())
  } catch {
    // Without storage it is loaded all the same.
  }
  window.location.reload()
}

/** A check older than this is made again when the page opens. */
const FRESH = 10 * 60_000
/** Long enough to be seen when the answer comes at once. */
const SEEN = 600

/**
 * The version and the upgrade, watched through Servera's own restart (ADR 0070): while it is away
 * the same questions are asked until the new version answers, which then loads its own dashboard.
 */
export function useUpgrade() {
  const qc = useQueryClient()
  const upgrade = useQuery({
    queryKey: keys.upgrade,
    queryFn: api.upgradeInfo,
    refetchInterval: (q) => (underWay(q.state.data) ? 2000 : 60_000),
    retry: (count): boolean => watching || count < 1,
    retryDelay: 2000,
  })
  const u = upgrade.data
  const watching: boolean = underWay(u)
  const version = useQuery({ ...versionQuery, refetchInterval: watching ? 3000 : false, retry: (count) => watching || count < 2, retryDelay: 2000 })
  const v = version.data
  const noVersion = useFailure(version)
  const noUpgrade = useFailure(upgrade)

  if (v) loaded ??= v.current
  const mine = !!v && v.current === loaded
  useEffect(() => {
    if (v && !mine) loadItsOwn()
  }, [v, mine])

  // Whether there is an upgrade to greet is decided once, when none is under way any more, and
  // before it counts as seen (ADR 0069).
  const [greets, setGreets] = useState<boolean>()
  if (greets === undefined && v && u && !watching && mine) setGreets(justUpgraded(v, u))
  const seen = useMutation({ mutationFn: api.dismissUpdateNotice, meta: { silent: true }, onSuccess: (fresh) => qc.setQueryData(keys.version, fresh) })
  const unseen = greets !== undefined && mine && !v.updateAvailable && !!v.upgradedAt && !same(v.notice.seen, v.current)
  useEffect(() => {
    if (unseen && seen.isIdle) seen.mutate({ seen: loaded })
  }, [unseen, seen])

  const check = useMutation({
    mutationFn: async (_by: 'page' | 'hand') => (await Promise.all([api.checkVersion(), new Promise((r) => setTimeout(r, SEEN))]))[0],
    meta: { silent: true }, // the head says it
    onSuccess: (fresh) => {
      qc.setQueryData(keys.version, fresh)
      // Whether Servera can go to a release is asked again once the release is known.
      if (fresh.latest?.version !== v?.latest?.version) void qc.invalidateQueries({ queryKey: keys.upgrade })
    },
  })
  useEffect(() => {
    if (!v || watching || !v.checkEnabled || !isRelease(v.current) || !check.isIdle) return
    if (!v.checkedAt || Date.now() - Date.parse(v.checkedAt) > FRESH) check.mutate('page')
  }, [v, watching, check])

  return {
    v,
    u,
    error: noVersion ?? noUpgrade,
    retry: () => void Promise.all([version.refetch(), upgrade.refetch()]),
    /** Servera does not answer: it restarts on the new version. */
    away: watching && (upgrade.failureCount > 1 || version.failureCount > 1),
    greets,
    check,
    /** Said while it goes on, when it was asked for or nothing is known yet. */
    checking: check.isPending && (check.variables === 'hand' || !v?.checkedAt),
    /** Resolves once the page shows what was just started. */
    follow: () => qc.refetchQueries({ queryKey: keys.upgrade }),
  }
}
