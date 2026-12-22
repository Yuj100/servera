/**
 * The ways to start, in the one order they have everywhere (docs/design/experience.md, "Add"), and
 * what else people call each of them.
 */
export const CHOICES = [
  { key: 'git', name: 'Git Repository', words: 'github gitlab gitea forgejo codeberg repo source code push branch app website static dockerfile nextjs next js react vue svelte astro remix nuxt express django flask fastapi rails laravel spring java rust' },
  { key: 'folder', name: 'Folder', words: 'directory upload zip archive drop drag local computer files website static html project' },
  { key: 'database', name: 'Database', words: 'db data store' },
  { key: 'template', name: 'Template', words: 'apps catalogue ready made one click self hosted stack' },
  { key: 'image', name: 'Container Image', words: 'docker registry hub ghcr' },
  { key: 'function', name: 'Function', words: 'serverless lambda edge worker webhook endpoint api code script' },
  { key: 'cron', name: 'Cron Job', words: 'schedule scheduled task timer periodic every each minute hour hourly day daily night nightly midnight week weekly weekdays month monthly' },
  { key: 'bucket', name: 'Bucket', words: 's3 storage object files uploads images minio r2' },
  { key: 'compose', name: 'Compose File', words: 'docker yaml yml stack import' },
  { key: 'railway', name: 'Move from Railway', words: 'import migrate migration' },
  { key: 'empty', name: 'Empty Service', words: 'blank nothing scratch' },
  { key: 'prompt', name: 'Copy a Prompt for Your Agent', words: 'claude cursor codex copilot gemini windsurf mcp vibe' },
] as const

export type Choice = (typeof CHOICES)[number]['key']

/** At home the last way to start with nothing is a project, in a project it is a service. */
export const choiceName = (key: Choice, home: boolean) => (key === 'empty' && home ? 'Empty Project' : CHOICES.find((c) => c.key === key)!.name)
