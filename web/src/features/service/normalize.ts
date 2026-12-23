import type { ServiceConfig } from '@/lib/types'

const str = (v: string | undefined): string | undefined => (v?.trim() ? v : undefined)

/** Drops what is empty or has no meaning for the source, and keeps the rest of the settings. */
export function normalize(c: ServiceConfig): ServiceConfig {
  const { source, build, deploy, networking, backup } = c
  // A function can be a folder of a repository too (ADR 0067), and an upload is built like one.
  const fromRepo = source.type === 'repo' || (source.type === 'code' && !!str(source.repo))
  const built = source.type === 'repo' || source.type === ''
  const isStatic = built && build.builder === 'static'
  const checked = !!(str(deploy.healthcheckPath) || str(deploy.healthcheckCommand))
  return {
    ...c,
    source: {
      ...source,
      repo: fromRepo ? str(source.repo) : undefined,
      branch: fromRepo ? str(source.branch) : undefined,
      rootDir: fromRepo || built ? str(source.rootDir) : undefined,
      watchPaths: fromRepo && source.watchPaths?.length ? source.watchPaths : undefined,
      image: source.type === 'image' ? str(source.image) : undefined,
      request: source.type === 'http' ? source.request : undefined,
      autoDeploy: fromRepo && source.autoDeploy,
      waitForCI: (fromRepo && source.autoDeploy && source.waitForCI) || undefined,
    },
    build: {
      ...build,
      builder: (built && build.builder) || undefined,
      dockerfilePath: built ? str(build.dockerfilePath) : undefined,
      buildCommand: built ? str(build.buildCommand) : undefined,
      staticDir: isStatic ? str(build.staticDir) : undefined,
      spaFallback: (isStatic && build.spaFallback) || undefined,
      buildServer: (built && build.buildServer) || undefined,
    },
    deploy: {
      ...deploy,
      startCommand: str(deploy.startCommand),
      user: str(deploy.user),
      workingDir: str(deploy.workingDir),
      shmSizeMB: deploy.shmSizeMB || undefined,
      preDeployCommand: str(deploy.preDeployCommand),
      healthcheckPath: str(deploy.healthcheckPath),
      healthcheckCommand: str(deploy.healthcheckCommand),
      // Without a check of its own a new version is still waited for, until its port answers.
      healthcheckTimeout: deploy.healthcheckTimeout || undefined,
      liveness: (checked && deploy.liveness) || undefined,
      cronSchedule: str(deploy.cronSchedule),
      restartPolicy: deploy.restartPolicy || undefined,
      maxRestarts: deploy.maxRestarts || undefined,
      drainSeconds: deploy.drainSeconds || undefined,
      overlapSeconds: deploy.overlapSeconds ?? undefined,
      resources: {
        ...deploy.resources,
        cpus: deploy.resources.cpus || undefined,
        memoryMB: deploy.resources.memoryMB || undefined,
      },
    },
    networking: { ...networking, port: networking.port || undefined },
    backup: { ...backup, schedule: str(backup.schedule), retentionDays: backup.retentionDays || undefined },
  }
}
