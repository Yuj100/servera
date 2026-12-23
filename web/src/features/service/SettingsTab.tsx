import { Navigate, useNavigate } from '@tanstack/react-router'
import { useCallback, useEffect, useMemo, useRef, type ReactNode } from 'react'
import { projectRoute } from '@/app/router'
import { Page } from '@/components/Page'
import { Group, Groups } from '@/components/Pane'
import { useTCPProxies } from '@/lib/queries'
import { useCanDeploy } from '@/lib/workspace'
import type { ServiceContext } from './ServicePage'
import { Alerts } from './settings/Alerts'
import { deployedConfig, isSet, onlySends } from './settings/config'
import { DatabasePane } from './settings/DatabasePane'
import { Deploy } from './settings/Deploy'
import { DeleteGroup, IconRow, NameRow } from './settings/General'
import { Networking } from './settings/Networking'
import { settingPanes, settingPlace, type SettingPane } from './settings/panes'
import { Scale } from './settings/Scale'
import { Source } from './settings/Source'
import { SettingsContext, useShownConfig } from './settings/useSettings'

type Search = Record<string, unknown>

/**
 * A service's settings, on one page (experience.md, "Settings"): what it is called, then its parts under their names.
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
  // Nothing listens where only a request is sent, so it has no address, unless one was left from before.
  const proxies = useTCPProxies(service.id, ctx.environment.id)
  const listens = !onlySends(config, ctx.node) || ctx.node.domains.length > 0 || !!proxies.data?.length || isSet(config, 'networking.port')
  const panes = settingPanes(service.kind).filter(({ id }) => id !== 'networking' || listens)
  // The address is shorter then, and the page stays where it was led.
  const onShown = useCallback(() => void navigate({ to: '.', search: (prev: Search) => ({ ...prev, section: undefined, target: undefined }), replace: true, resetScroll: false }), [navigate])
  const page = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const part = section && !row ? page.current?.querySelector(`[data-part="${pane}"]`) : undefined
    if (!part) return
    part.scrollIntoView({ block: 'start' })
    onShown()
  }, [section, row, pane, onShown])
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
  return (
    <SettingsContext value={settings}>
      <Page>
        <h1 className="sr-only">Settings</h1>
        <div ref={page}>
          <Groups>
            <Group>
              <NameRow />
              <IconRow />
            </Group>
            {panes.map(({ id, label }) => (
              <Part key={id} id={id} title={label}>
                {body(id)}
              </Part>
            ))}
            <DeleteGroup onDeleted={onDeleted} />
          </Groups>
        </div>
      </Page>
    </SettingsContext>
  )
}

/** One part of the page under its name, where an address can lead (?section=networking). */
function Part({ id, title, children }: { id: string; title: ReactNode; children: ReactNode }) {
  return (
    <section data-part={id} aria-label={typeof title === 'string' ? title : undefined} className="scroll-mt-4">
      <h2 className="mb-2.5 flex min-h-8 items-center px-1 text-subtitle font-semibold tracking-[-0.01em]">{title}</h2>
      {children}
    </section>
  )
}

function body(pane: SettingPane) {
  switch (pane) {
    case 'source':
      return <Source />
    case 'networking':
      return <Networking />
    case 'deploy':
      return <Deploy />
    case 'scale':
      return <Scale />
    case 'alerts':
      return <Alerts />
  }
}
