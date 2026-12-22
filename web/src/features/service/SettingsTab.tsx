import { Navigate, useNavigate, type LinkProps } from '@tanstack/react-router'
import { useCallback, useMemo } from 'react'
import { projectRoute } from '@/app/router'
import { Page } from '@/components/Page'
import { SettingsFrame } from '@/components/Pane'
import { useCanDeploy } from '@/lib/workspace'
import type { ServiceContext } from './ServicePage'
import { Alerts } from './settings/Alerts'
import { deployedConfig } from './settings/config'
import { DatabasePane } from './settings/DatabasePane'
import { Deploy } from './settings/Deploy'
import { General } from './settings/General'
import { Networking } from './settings/Networking'
import { settingPanes, settingPlace, type SettingPane } from './settings/panes'
import { Scale } from './settings/Scale'
import { Source } from './settings/Source'
import { Storage } from './settings/Storage'
import { SettingsContext, useShownConfig } from './settings/useSettings'

type Search = Record<string, unknown>

/**
 * A service's settings (experience.md, "Settings"): the words of its panes, and the one that is open. A database's are one page.
 * What is saved here waits for a deploy; what applies at once is a domain, a volume, an alert or a name.
 */
export function SettingsTab({ ctx, onDeleted }: { ctx: ServiceContext; onDeleted: () => void }) {
  const { service } = ctx.node
  const { section, target } = projectRoute.useSearch()
  const navigate = useNavigate()
  const canEdit = useCanDeploy(ctx.projectId)
  const config = useShownConfig(ctx)
  const { pane, row: named } = settingPlace(service.kind, section, target)
  // While a push deploys nothing, the switch that brings this one back is shown in its place.
  const row = named === 'source.waitForCI' && !config.source.autoDeploy ? 'source.autoDeploy' : named
  // The address is shorter then, and the page stays where the row was shown.
  const onShown = useCallback(() => void navigate({ to: '.', search: (prev: Search) => ({ ...prev, ...opens(pane) }), replace: true, resetScroll: false }), [navigate, pane])
  const settings = useMemo(
    () => ({ ctx, config, deployed: deployedConfig(ctx.node), canEdit, target: row, onShown }),
    [ctx, config, canEdit, row, onShown],
  )
  // Where the schedule of a database's backups was before they had a page.
  if (section === 'backups' && service.kind === 'database' && !service.standbyOf) {
    return <Navigate to="." search={(prev: Search) => ({ ...prev, tab: 'backups' as const, section: undefined, target: undefined })} replace />
  }
  if (service.kind === 'database') {
    return (
      <SettingsContext value={settings}>
        <Page>
          <h1 className="sr-only">Settings</h1>
          <DatabasePane onDeleted={onDeleted} />
        </Page>
      </SettingsContext>
    )
  }
  const panes = settingPanes(service.kind)
  return (
    <SettingsContext value={settings}>
      <SettingsFrame
        label={`${service.name} settings`}
        // Replaced in the history like the service's own places, so Back leaves the service.
        items={panes.map((p) => ({ id: p.id, label: p.label, to: { to: '.', search: (prev: Search) => ({ ...prev, ...opens(p.id) }), replace: true } as LinkProps, current: p.id === pane }))}
        pane={`${service.id}/${pane}`}
      >
        <h1 className="sr-only">{panes.find((p) => p.id === pane)?.label}</h1>
        {body(pane, onDeleted)}
      </SettingsFrame>
    </SettingsContext>
  )
}

/** The address of a pane: the first one has none of its own. */
const opens = (pane: SettingPane) => ({ section: pane === 'general' ? undefined : pane, target: undefined })

function body(pane: SettingPane, onDeleted: () => void) {
  switch (pane) {
    case 'general':
      return <General onDeleted={onDeleted} />
    case 'source':
      return <Source />
    case 'networking':
      return <Networking />
    case 'deploy':
      return <Deploy />
    case 'scale':
      return <Scale />
    case 'storage':
      return <Storage />
    case 'alerts':
      return <Alerts />
  }
}
