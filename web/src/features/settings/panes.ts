import { useNavigate, type LinkProps } from '@tanstack/react-router'
import { useEffect } from 'react'
import { SETTINGS_PANES, type SettingsPane } from '@/lib/places'
import { isTypingTarget, overlayOpen } from '@/lib/platform'
import { useIsAdmin } from '@/lib/queries'
import { useWorkspace } from '@/lib/workspace'

/** The panes that are pages of another; the others are in the side list. */
export const UNDER: Partial<Record<SettingsPane, SettingsPane>> = { agents: 'you', administrators: 'people', 'sign-in': 'people', activity: 'people' }

/** The panes a person can use: the installation's are its administrator's (ADR 0042). */
export function useVisiblePanes(): SettingsPane[] {
  const isAdmin = useIsAdmin()
  const { current } = useWorkspace()
  const manages = current?.role === 'owner' || current?.role === 'admin'
  const deploys = !!current && current.role !== 'viewer'
  const can: Record<SettingsPane, boolean> = {
    you: true,
    agents: true,
    notifications: isAdmin,
    backups: isAdmin,
    domains: isAdmin,
    sources: isAdmin || deploys,
    extensions: isAdmin,
    people: !!current,
    administrators: isAdmin,
    'sign-in': isAdmin,
    activity: manages,
    updates: isAdmin,
  }
  return SETTINGS_PANES.filter((p) => can[p])
}

/** Escape leads from a page back to the one it is under, unless something over it takes the key. */
export function useEscapeTo(to: LinkProps | undefined) {
  const navigate = useNavigate()
  const place = to && JSON.stringify(to)
  useEffect(() => {
    if (!place) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !isTypingTarget(e.target) && !overlayOpen()) void navigate(JSON.parse(place) as LinkProps)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [place, navigate])
}
