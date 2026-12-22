import { GITHUB_REPO_RE } from '@/lib/github'
import { readRun } from './dockerRun'

/**
 * What a text can only be, by its shape: a repository's address, an image's name, a Compose file or
 * the command that runs an `image`. What it may mean ("wordpress", "postgres 16") is found among what
 * there is to add (find.ts).
 */
export type Meaning =
  | { is: 'repo'; repo: string; branch?: string; rootDir?: string }
  | { is: 'image'; image: string }
  | { is: 'compose'; content?: string; url?: string; image?: string }

/** An image's name with its registry, path, tag and digest. */
const IMAGE = /^(?:[a-z0-9][a-z0-9.-]*(?::\d+)?\/)?[a-z0-9][a-z0-9._-]*(?:\/[a-z0-9][a-z0-9._-]*)*(?::[\w][\w.-]{0,127})?(?:@sha256:[0-9a-f]{64})?$/

/** Hosts that serve images and nothing else. */
const REGISTRY = /^(?:docker\.io|ghcr\.io|quay\.io|gcr\.io|[\w-]+\.gcr\.io|[\w-]+-docker\.pkg\.dev|registry\.gitlab\.com|public\.ecr\.aws|mcr\.microsoft\.com|lscr\.io|registry\.[\w.-]+)(?::\d+)?$/
/** Hosts, or products in a host's name, that serve repositories. */
const GIT_HOST = /^(?:codeberg\.org|bitbucket\.org|git\..+|(?:.+\.)?(?:gitlab|gitea|forgejo)\..+)(?::\d+)?$/

const YAML_FILE = /\.ya?ml$/i

/** Whether a text is an image's name that says more than one word could: a tag, a digest or a path. */
export const isImage = (text: string) => IMAGE.test(text) && /[:/@]/.test(text)

/** The image a text names where one is asked for: a word is enough. */
export function readImage(text: string): string | undefined {
  const found = understand(text).find((m) => m.is === 'image')
  return found?.image ?? (IMAGE.test(text.trim()) ? text.trim() : undefined)
}

/** Every reading of a text's shape, the likeliest first. */
export function understand(text: string): Meaning[] {
  const whole = text.trim()
  if (!whole) return []
  if (/^\s*services\s*:/m.test(whole)) return [{ is: 'compose', content: text }]
  const run = readRun(whole)
  if (run) return IMAGE.test(run.image) ? [{ is: 'compose', ...run }] : []
  if (whole.includes('\n')) return []

  // A command copied from a README says the same as what it is given.
  const command = /^(?:\$\s+)?(git\s+clone|gh\s+repo\s+clone|docker\s+pull)\s+(.+)$/.exec(whole)
  const given = command?.[2].split(/\s+/).filter((a) => !a.startsWith('-'))
  if (command?.[1].startsWith('docker')) return given?.[0] && IMAGE.test(given[0]) ? [{ is: 'image', image: given[0] }] : []
  const t = given ? (given.find((a) => a.includes('/')) ?? '') : whole
  if (!t || /\s/.test(t)) return []

  const ssh = /^(?:ssh:\/\/)?git@([^:/\s]+)(?::\d+)?[:/](.+)$/i.exec(t)
  if (ssh) return repoAt(ssh[1].toLowerCase(), ssh[2])

  const url = /^(https?:)\/\/([^/\s?#]+)\/?([^\s?#]*)/i.exec(t)
  if (url) {
    const [, scheme, host, path] = url
    return fromAddress(host.toLowerCase(), path, t, scheme.toLowerCase())
  }

  const first = t.slice(0, t.indexOf('/')).toLowerCase()
  if (/^(?:www\.)?github\.com$|^hub\.docker\.com$/.test(first) || (GIT_HOST.test(first) && !REGISTRY.test(first) && !/:[\w.-]+$/.test(t))) {
    return fromAddress(first, t.slice(first.length + 1), `https://${t}`)
  }
  const image: Meaning[] = isImage(t) ? [{ is: 'image', image: t }] : []
  // owner/name is GitHub's way to write a repository, and Docker Hub's to write an image.
  if (GITHUB_REPO_RE.test(t) && !first.includes('.')) return [{ is: 'repo', repo: t.replace(/\.git$/, '') }, ...image]
  return image
}

function fromAddress(host: string, path: string, address: string, scheme = 'https:'): Meaning[] {
  const parts = path.replace(/\/+$/, '').split('/').filter(Boolean)
  if (YAML_FILE.test(path)) return [{ is: 'compose', url: address }]
  if (host === 'hub.docker.com') {
    const image = parts[0] === '_' ? parts[1] : parts[0] === 'r' && parts[2] ? `${parts[1]}/${parts[2]}` : undefined
    return image ? [{ is: 'image', image }] : []
  }
  if (REGISTRY.test(host)) {
    // quay.io's page of an image has a word more than its name.
    const image = `${host}/${parts.filter((p, i) => !(host === 'quay.io' && i === 0 && p === 'repository')).join('/')}`
    return parts.length && isImage(image) ? [{ is: 'image', image }] : []
  }
  return repoAt(host, parts.join('/'), scheme)
}

/** A repository on a host, with the branch and folder its page is open on. */
function repoAt(host: string, path: string, scheme = 'https:'): Meaning[] {
  const parts = path.replace(/\/+$/, '').split('/').filter(Boolean)
  if (parts.length < 2) return []
  const name = (list: string[]) => list.join('/').replace(/\.git$/, '')
  if (/^(?:www\.)?github\.com$/.test(host)) {
    const [owner, repo, page, branch, ...dir] = parts
    return [{ is: 'repo', repo: name([owner, repo]), ...(page === 'tree' && at(branch, dir)) }]
  }
  // GitLab's pages are after "/-/", Gitea's and Forgejo's after "/src/branch/".
  const dash = parts.indexOf('-')
  const src = parts.findIndex((p, i) => i === 2 && p === 'src' && parts[i + 1] === 'branch')
  const end = dash > 1 ? dash : src > 1 ? src : parts.length
  const [branch, ...dir] = dash > 1 && parts[dash + 1] === 'tree' ? parts.slice(dash + 2) : src > 1 ? parts.slice(src + 2) : []
  return [{ is: 'repo', repo: `${scheme}//${host}/${name(parts.slice(0, end))}`, ...at(branch, dir) }]
}

const at = (branch: string | undefined, dir: string[]) => ({
  ...(branch && { branch: decodeURIComponent(branch) }),
  ...(dir.length > 0 && { rootDir: dir.map(decodeURIComponent).join('/') }),
})
