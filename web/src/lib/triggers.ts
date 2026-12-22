/** What started a deployment, in words (experience.md, "Language"). */
export function triggerName(trigger: string): string {
  const names: Record<string, string> = {
    manual: 'deployed by hand',
    cli: 'from the command line',
    push: 'from a push',
    create: 'when created',
    import: 'imported',
    redeploy: 'redeployed',
    rollback: 'put back',
    restore: 'restored after a failed deployment',
    undelete: 'when put back after a delete',
    rebuild: 'by a database rebuild',
    config: 'after a settings change',
    move: 'moved to another server',
    'move-rollback': 'moved back to its server',
    failover: 'took over after its server was lost',
    'standby-follow': 'to follow its database',
    'image-update': 'to a newer image',
    'image-auto-update': 'to a newer image, in its update window',
    schedule: 'on schedule',
    'data-import': 'after its data was imported',
    'password-rotation': 'after a password change',
    'bucket-credentials': 'after new bucket credentials',
    'bucket-recreated': 'after its bucket was recreated',
  }
  return names[trigger] ?? trigger
}
