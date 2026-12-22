import type { DeployConfig } from '@/lib/types'

export type ScaleConfig = NonNullable<DeployConfig['scale']>

/** How many instances a function has, with the server's own numbers where none is set (ScaleConfig.Defaults). */
export function instances({ minInstances: least = 0, maxInstances }: ScaleConfig): string {
  const most = Math.max(maxInstances || 3, least)
  return least === most ? String(most) : least === 0 ? `Up to ${most}` : `${least} to ${most}`
}
