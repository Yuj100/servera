import { lazy, Suspense } from 'react'
import { MarkLoader } from '@/app/Logo'
import { Page } from '@/components/Page'
import { openPlace, volumePlaces, type ServiceTab } from '@/lib/places'
import type { CanvasService, Environment, Volume } from '@/lib/types'
import { Head } from '../backups/Head'
import { useRuns } from '../backups/useProtection'
import { VolumeSettings } from './VolumeSettings'
import { VolumeUsage } from './VolumeUsage'

const Backups = lazy(() => import('../backups/Backups').then((m) => ({ default: m.Backups })))

/** A volume, up close, opened from the strip under its service's card. */
export function VolumePage({ projectId, environment, node, volume, tab, onClose, onOpenService }: { projectId: string; environment: Environment; node: CanvasService; volume: Volume; tab: ServiceTab | undefined; onClose: () => void; onOpenService: () => void }) {
  const { service, config, volumes } = node
  const runs = useRuns(node)
  const at = { projectId, envId: environment.id, node, volume }
  // A database's volume is backed up as the database, in its own Backups.
  const place = openPlace(volumePlaces(service.kind === 'database'), tab)
  if (place === 'backups') {
    // Of a service with several, the first is the one that is backed up and restored.
    if (volumes[0].id !== volume.id) {
      return (
        <Page>
          <Head says={{ tone: 'neutral', title: 'Not backed up', facts: [{ id: 'where', text: `Servera backs up one volume of each service. For ${service.name}, it is ${volumes[0].name}.` }], more: [] }} />
        </Page>
      )
    }
    return (
      <Suspense fallback={<MarkLoader className="animate-appear" />}>
        <Backups subject={{ projectId, envId: environment.id, service, config, name: volume.name, isVolume: true, ...runs, markPending: () => {} }} />
      </Suspense>
    )
  }
  return <Page>{place === 'settings' ? <VolumeSettings {...at} onDeleted={onClose} onOpenService={onOpenService} /> : <VolumeUsage {...at} />}</Page>
}
