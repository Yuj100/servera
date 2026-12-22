import type { Service, SourceConfig } from './types'
import { GIT_PROVIDER_NAMES, repoProvider } from './github'

const engines: Record<string, { label: string; color: string }> = {
  postgres: { label: 'PostgreSQL', color: '#4a8fd8' },
  redis: { label: 'Redis', color: '#e5484d' },
  valkey: { label: 'Redis', color: '#e5484d' },
  mysql: { label: 'MySQL', color: '#f29111' },
  mariadb: { label: 'MariaDB', color: '#c0765a' },
  mongo: { label: 'MongoDB', color: '#3fa037' },
}

/** A function's runtime, by name (ADR 0067). */
const RUNTIMES: Record<string, string> = { bun: 'Bun', node: 'Node', python: 'Python', deno: 'Deno', go: 'Go', php: 'PHP' }

export function engineInfo(service: Pick<Service, 'template' | 'icon'>): { label: string; color: string } | undefined {
  return engines[service.template] ?? engines[service.icon]
}
