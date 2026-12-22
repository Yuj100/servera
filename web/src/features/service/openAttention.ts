import { useNavigate } from '@tanstack/react-router'
import { serviceTab } from '@/lib/places'
import type { Attention } from '@/lib/types'

/** Where an item is fixed, in words: the button that takes you there. */
export function attentionPlace(a: Attention): string {
  if (a.tab === 'variables') return 'Variables'
  if (a.kind === 'port') return 'Port'
  if (a.kind === 'secret') return 'Deployment'
  if (a.section === 'networking') return 'Domains'
  if (a.section === 'source') return 'Source'
  return 'Settings'
}

/** Opens a service where an item is fixed: the place, the pane of its settings, and what in it lights up. */
export function useOpenAttention(projectId: string) {
  const navigate = useNavigate()
  return (serviceId: string, a: Attention) => {
    const tab = serviceTab(a.tab) ?? 'overview'
    void navigate({
      to: '/projects/$projectId',
      params: { projectId },
      search: (prev) => ({ ...prev, service: serviceId, tab, section: a.section, ...(a.kind === 'secret' ? { target: undefined, deployment: a.target } : { target: a.target, deployment: undefined }) }),
    })
  }
}
