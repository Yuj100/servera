import type { ProjectListItem, UUID } from '@/lib/types'

/** What deleting a project, or one of its environments, does to what runs in it: as little as is true of it. */
export function whatStops(projects: ProjectListItem[] | undefined, projectId: UUID, environmentId?: UUID): string {
  const project = projects?.find((p) => p.id === projectId)
  const services = environmentId ? project?.environments?.find((e) => e.id === environmentId)?.services : project?.services
  if (services === 0) return ''
  if (project?.preview && !project.preview.some((s) => s.kind === 'database')) return 'Everything in it stops. '
  return 'Running databases are backed up once more, then everything in it stops. '
}
