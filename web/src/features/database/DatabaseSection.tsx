import type { ReactNode } from 'react'
import { Group, Groups } from '@/components/Pane'
import type { ServiceContext } from '../service/ServicePage'
import { ConnectionRow, PoolingRows } from './ConnectionRows'
import { ExtensionsRow } from './ExtensionsRow'
import { AvailabilityRows, PrimaryLost } from './HighAvailability'
import { VersionRows } from './VersionSetting'

/**
 * What only a database has (experience.md, "Settings"): how it is reached, what it runs, and what
 * stands in for it. `password` and `upkeep` are rows of the settings around it, in their place here.
 */
export function DatabaseSection({ ctx, password, upkeep }: { ctx: ServiceContext; password?: ReactNode; upkeep?: ReactNode }) {
  const { service } = ctx.node
  // A standby is a copy (ADR 0032): its version, its password and the rest are its database's.
  if (service.standbyOf) {
    return (
      <Group>
        <AvailabilityRows ctx={ctx} />
        <ConnectionRow ctx={ctx} />
      </Group>
    )
  }
  const postgres = service.database?.engine === 'postgres'
  return (
    <Groups>
      {postgres && <PrimaryLost ctx={ctx} />}
      <Group>
        <ConnectionRow ctx={ctx} />
        {password}
        {postgres && <PoolingRows ctx={ctx} />}
      </Group>
      <Group>
        <VersionRows ctx={ctx} />
        {postgres && <ExtensionsRow ctx={ctx} />}
        {upkeep}
      </Group>
      {postgres && (
        <Group>
          <AvailabilityRows ctx={ctx} />
        </Group>
      )}
    </Groups>
  )
}

// The same rows, each in a pane of its own.

export function ConnectionSetting({ ctx }: { ctx: ServiceContext }) {
  return (
    <Group>
      <ConnectionRow ctx={ctx} />
    </Group>
  )
}

export function PoolingSetting({ ctx }: { ctx: ServiceContext }) {
  return (
    <Group>
      <PoolingRows ctx={ctx} />
    </Group>
  )
}

export function ExtensionsSetting({ ctx }: { ctx: ServiceContext }) {
  return (
    <Group>
      <ExtensionsRow ctx={ctx} />
    </Group>
  )
}
