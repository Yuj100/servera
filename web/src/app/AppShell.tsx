import { Outlet, useNavigate, useRouterState } from '@tanstack/react-router'
import { lazy, Suspense, useCallback, useEffect, useMemo, useState } from 'react'
import { RecentlyDeletedDialog } from '@/features/deleted/RecentlyDeleted'
import { useDeletedNews } from '@/lib/deleted'
import { useJoinedNote } from '@/lib/joinedNote'
import { useLiveChanges } from '@/lib/liveChanges'
import { isTypingTarget } from '@/lib/platform'
import { HomeBar } from './HomeBar'
import { ProjectLayout } from './ProjectLayout'
import { ShortcutsDialog } from './ShortcutsDialog'
import { WindowActionsContext, type WindowActions } from './windowActions'

// Both are read once they are asked for: a page does not wait for a dialog nobody opened.
const SearchDialog = lazy(() => import('@/features/search/SearchDialog').then((m) => ({ default: m.SearchDialog })))
const AddDialog = lazy(() => import('@/features/add/AddDialog').then((m) => ({ default: m.AddDialog })))

type Layer = 'search' | 'add' | 'shortcuts' | 'deleted'

/**
 * The window (experience.md, "The places"): the bar of the place that is open, its page, and the
 * layers that can be called from anywhere, one at a time.
 */
export function AppShell() {
  const [layer, setLayer] = useState<Layer | null>(null)
  // A dialog stays once it was opened, so that it can leave the way it came.
  const [opened, setOpened] = useState<Layer[]>([])
  const navigate = useNavigate()
  const location = useRouterState({ select: (s) => s.location })
  const projectId = /^\/projects\/([^/]+)/.exec(location.pathname)?.[1]
  const environmentId = (location.search as { env?: string }).env
  useLiveChanges()
  useDeletedNews()
  useJoinedNote()

  const show = useCallback((l: Layer) => {
    setOpened((o) => (o.includes(l) ? o : [...o, l]))
    setLayer(l)
  }, [])
  const actions = useMemo<WindowActions>(
    () => ({
      search: () => show('search'),
      // Outside a project there is nothing to add to: it starts a new one.
      add: () => (projectId ? show('add') : void navigate({ to: '/new' })),
      shortcuts: () => show('shortcuts'),
      recentlyDeleted: () => show('deleted'),
    }),
    [show, navigate, projectId],
  )
  const bind = (l: Layer) => ({ open: layer === l, onOpenChange: (o: boolean) => setLayer(o ? l : null) })

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && !e.altKey && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        if (layer === (e.shiftKey ? 'add' : 'search')) setLayer(null)
        else if (e.shiftKey) actions.add()
        else actions.search()
        return
      }
      if (e.key === '?' && !e.metaKey && !e.ctrlKey && !isTypingTarget(e.target)) {
        e.preventDefault()
        actions.shortcuts()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [actions, layer])

  return (
    <WindowActionsContext.Provider value={actions}>
      <a
        href="#main"
        className="sr-only z-50 rounded-xs bg-accent px-3 py-2 text-accent-fg focus:not-sr-only focus:fixed focus:top-2 focus:left-2"
      >
        Skip to content
      </a>
      {/* Inside a project the window belongs to the project: its own bar, rail and places. */}
      {projectId ? (
        <ProjectLayout projectId={projectId} />
      ) : (
        <div className="flex h-full flex-col bg-bg">
          <HomeBar />
          <main id="main" className="relative min-h-0 flex-1">
            <Outlet />
          </main>
        </div>
      )}
      <Suspense>
        {opened.includes('search') && <SearchDialog {...bind('search')} projectId={projectId} environmentId={environmentId} />}
        {projectId && opened.includes('add') && <AddDialog key={projectId} {...bind('add')} projectId={projectId} environmentId={environmentId} />}
      </Suspense>
      <ShortcutsDialog {...bind('shortcuts')} />
      <RecentlyDeletedDialog {...bind('deleted')} />
    </WindowActionsContext.Provider>
  )
}
