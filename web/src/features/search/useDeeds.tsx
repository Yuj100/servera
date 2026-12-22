import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { toast } from 'sonner'
import { NewWorkspaceDialog } from '@/app/NewWorkspaceDialog'
import { useSignOut } from '@/app/useSignOut'
import { useWindowActions } from '@/app/windowActions'
import { NewEnvironmentDialog } from '@/features/project/EnvironmentSwitcher'
import { ReviewChangesDialog } from '@/features/project/ReviewChangesDialog'
import { SyncEnvironmentDialog } from '@/features/project/SyncEnvironmentDialog'
import { keys, openingEnvironment, projectQuery, useDeployChanges } from '@/lib/queries'
import { setTheme } from '@/lib/theme'
import { setCurrentWorkspace } from '@/lib/workspace'
import type { Deed } from './lines'
import { showEverything, useArrange } from './map'
import { DoToService } from './ServiceDoings'

type Asking = 'review' | 'new-environment' | 'sync' | 'new-workspace'

/** Does what a line of Search says. `dialogs` are the questions some of them ask, once Search is gone. */
export function useDeeds(projectId: string | undefined, env: string | undefined) {
  const window = useWindowActions()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const signOut = useSignOut()
  const [asking, setAsking] = useState<Asking | null>(null)
  const [service, setService] = useState<{ n: number; deed: Extract<Deed, { do: 'service' }> } | null>(null)
  // What was asked in a project does not wait for the next one.
  const [over, setOver] = useState(projectId)
  if (over !== projectId) {
    setOver(projectId)
    setAsking(null)
  }

  const project = useQuery({ ...projectQuery(projectId ?? ''), enabled: !!projectId })
  const environments = project.data?.environments ?? []
  const environment = environments.find((e) => e.id === env) ?? openingEnvironment(environments)
  const deploy = useDeployChanges(projectId ?? '', environment?.id ?? '')
  const arrange = useArrange(projectId ?? '', environment?.id ?? '')

  const act = (deed: Deed) => {
    switch (deed.do) {
      case 'service':
        return setService((s) => ({ n: (s?.n ?? 0) + 1, deed }))
      case 'deploy':
        return deploy.mutate(
          { services: deed.services.map((s) => s.id) },
          {
            onSuccess: (res) => {
              for (const f of res.failed) toast.error(`${f.name}: ${f.error}`)
              const n = res.deployments.length
              if (n > 0) toast.success(n === 1 && deed.services.length === 1 ? `Deploying ${deed.services[0].name}` : `Deploying ${n} ${n === 1 ? 'service' : 'services'}`)
            },
          },
        )
      case 'theme':
        return setTheme(deed.theme)
      case 'workspace':
        setCurrentWorkspace(deed.id)
        return void navigate({ to: '/' })
      case 'add':
        return window.add()
      case 'shortcuts':
        return window.shortcuts()
      case 'deleted':
        return window.recentlyDeleted()
      case 'arrange':
        return arrange.mutate()
      case 'fit':
        return showEverything()?.click()
      case 'sign-out':
        return signOut()
      case 'again':
        return void qc.invalidateQueries({ queryKey: keys.projects })
      default:
        return setAsking(deed.do)
    }
  }

  const ask = (what: Asking) => ({ open: asking === what, onOpenChange: (o: boolean) => setAsking(o ? what : null) })
  const dialogs = (
    <>
      {service && <DoToService key={service.n} deed={service.deed} />}
      <NewWorkspaceDialog {...ask('new-workspace')} />
      {projectId && environment && (
        <>
          <ReviewChangesDialog {...ask('review')} projectId={projectId} environmentId={environment.id} />
          <SyncEnvironmentDialog {...ask('sync')} projectId={projectId} environments={environments} target={environment} />
          <NewEnvironmentDialog
            {...ask('new-environment')}
            projectId={projectId}
            environments={environments}
            defaultFrom={environment.id}
            onCreated={(id) => void navigate({ to: '/projects/$projectId', params: { projectId }, search: { env: id } })}
          />
        </>
      )}
    </>
  )
  return { act, dialogs }
}
