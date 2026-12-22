import { Outlet, useNavigate } from '@tanstack/react-router'
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { tripFrom } from '@/features/add/trip'
import { WindowDrop } from '@/features/add/WindowDrop'
import { RecentlyDeletedDialog } from '@/features/deleted/RecentlyDeleted'
import { useVisits } from '@/features/search/visits'
import { useAway } from '@/lib/answers'
import { isApiError } from '@/lib/api'
import { cn } from '@/lib/cn'
import { useDeletedNews } from '@/lib/deleted'
import { chooseFolder, type Dropped } from '@/lib/dropped'
import { useJoinedNote } from '@/lib/joinedNote'
import { useLiveChanges } from '@/lib/liveChanges'
import { isTypingTarget } from '@/lib/platform'
import { useProject } from '@/lib/queries'
import { useShown } from './useShown'
import { HomeBar } from './HomeBar'
import { MarkLoader } from './Logo'
import { ProjectBar } from './ProjectBar'
import type { ProjectSearch } from './router'
import { ShortcutsDialog } from './ShortcutsDialog'
import { SignInAgain } from './SignInAgain'
import { WindowActionsContext, type WindowActions } from './windowActions'

// A page waits for neither, but Search is read along with it: it gets the first letter typed after ⌘K.
void import('@/features/search/SearchDialog').catch(() => {})
const SearchDialog = lazy(() => import('@/features/search/SearchDialog').then((m) => ({ default: m.SearchDialog })))
const readAdd = () => import('@/features/add/AddDialog')
const AddDialog = lazy(() => readAdd().then((m) => ({ default: m.AddDialog })))

const DropFolder = lazy(() => import('@/features/add/drop/DropFolder').then((m) => ({ default: m.DropFolder })))
// What was called is on its way: on a slow line its code is read first.
const coming = <MarkLoader className="pointer-events-none fixed inset-0 z-50 animate-appear" />

type Layer = 'search' | 'add' | 'shortcuts' | 'deleted'
const withLayer = (l: Layer) => (opened: Layer[]) => (opened.includes(l) ? opened : [...opened, l])

/** What is called from the keys does not open over a menu that still stands there. */
function closeMenu() {
  if (document.querySelector('[role=menu][data-state=open]')) document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
}

/**
 * The window (experience.md, "One frame"): one bar, the page under it, and the layers that can be
 * called from anywhere, one at a time.
 */
export function AppShell() {
  const [layer, setLayer] = useState<Layer | null>(null)
  // A dialog stays once it was opened, so that it can leave the way it came.
  const [opened, setOpened] = useState<Layer[]>(['search'])
  const navigate = useNavigate()
  const { pathname, search } = useShown()
  const named = /^\/projects\/([^/]+)/.exec(pathname)?.[1]
  // One that is gone is no place to be in: the window is that of everything you have.
  const { error } = useProject(named ?? '')
  const projectId = isApiError(error) && error.status === 404 ? undefined : named
  // A project's map fills the window and lies under the bar; every other page begins below it.
  const map = /^\/projects\/[^/]+\/?$/.test(pathname)
  const servers = pathname.startsWith('/servers')
  const { env: environmentId, service, volume, tab } = search as ProjectSearch
  useLiveChanges()
  const away = useAway()
  useEffect(() => {
    document.documentElement.toggleAttribute('data-away', away)
    return () => document.documentElement.removeAttribute('data-away')
  }, [away])
  useDeletedNews(pathname)
  useJoinedNote()
  useVisits()

  const show = useCallback((l: Layer) => {
    closeMenu()
    setOpened(withLayer(l))
    setLayer(l)
  }, [])
  // A folder that was dropped, or chosen in Add, which makes room for it.
  const [folder, setFolder] = useState<Dropped>()
  const take = useCallback((what: Dropped) => {
    closeMenu()
    setLayer(null)
    setFolder(what)
  }, [])
  const actions = useMemo<WindowActions>(
    () => ({
      search: () => show('search'),
      add: () => {
        // A page that has Add on it gives it the focus. Outside a project there is nothing to add to:
        // it starts a new one, or adds a server among them.
        const field = document.querySelector<HTMLInputElement>('main [data-add]')
        if (field) field.focus()
        else if (projectId) show('add')
        else void navigate(servers ? { to: '.', hash: 'add' } : { to: '/new' })
      },
      folder: () => chooseFolder(take),
      shortcuts: () => show('shortcuts'),
      recentlyDeleted: () => show('deleted'),
    }),
    [show, take, navigate, projectId, servers],
  )
  const bind = (l: Layer) => ({ open: layer === l, onOpenChange: (o: boolean) => setLayer(o ? l : null) })
  // What was open over a project does not wait for the next one.
  const [over, setOver] = useState(projectId)
  if (over !== projectId) {
    setOver(projectId)
    setLayer(null)
  }
  // The keyboard follows to the place that was gone to: what had it is in the bar, or gone.
  const main = useRef<HTMLElement>(null)
  const place = [pathname, service, volume, tab].join(' ')
  const was = useRef(place)
  useEffect(() => {
    if (was.current === place) return
    was.current = place
    const at = document.activeElement
    if (!at || at === document.body || at.closest('header, .at-foot')) main.current?.focus({ preventScroll: true })
  }, [place])

  // Add is read and put in place once the page is there: it opens at once, and gets the first letter typed.
  useEffect(() => {
    const timer = setTimeout(() => void readAdd().then(() => setOpened(withLayer('add')), () => {}), 1500)
    return () => clearTimeout(timer)
  }, [])
  // Back from connecting GitHub, Add goes on where it was left.
  useEffect(() => {
    if (!projectId || !tripFrom(projectId, 'dialog')) return
    const timer = setTimeout(() => show('add'))
    return () => clearTimeout(timer)
  }, [projectId, show])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      // A code editor has its own use for some of them: it deletes a line with ⇧⌘K.
      if (e.defaultPrevented) return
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
      <div className="relative h-full overflow-hidden bg-bg">
        {projectId ? <ProjectBar projectId={projectId} /> : <HomeBar />}
        <main ref={main} id="main" tabIndex={-1} className={cn('absolute inset-x-0 bottom-0 outline-none', map ? 'top-0' : 'top-14')}>
          <Outlet />
        </main>
        <WindowDrop projectId={projectId} onDrop={take} />
      </div>
      <Suspense fallback={layer === 'search' && coming}>
        {opened.includes('search') && <SearchDialog {...bind('search')} projectId={projectId} environmentId={environmentId} />}
      </Suspense>
      {projectId && opened.includes('add') && (
        // Its own, and new with it: neither Search nor the way to a project waits for it.
        <Suspense fallback={layer === 'add' && coming}>
          <AddDialog key={projectId} {...bind('add')} projectId={projectId} environmentId={environmentId} />
        </Suspense>
      )}
      {folder && (
        <Suspense fallback={coming}>
          <DropFolder given={folder} projectId={projectId} environmentId={environmentId} />
        </Suspense>
      )}
      <ShortcutsDialog {...bind('shortcuts')} />
      <RecentlyDeletedDialog {...bind('deleted')} />
      <SignInAgain />
    </WindowActionsContext.Provider>
  )
}
