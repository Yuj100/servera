import { shortSha } from './format'
import { repoLabel, repoProvider } from './github'
import type { Deployment } from './types'

/** What a deployment deployed, for its title and links: the commit, or the image. */
export function sourceOf(d: Deployment) {
  const repo = d.source.repo || d.config.source.repo
  const image = d.source.image || d.image || d.config.source.image
  const title = d.source.message?.split('\n')[0] || (d.source.commit ? `Commit ${shortSha(d.source.commit)}` : image || repo || 'Deployment')
  const github = repo && /github\.com|^[\w.-]+\/[\w.-]+$/.test(repo) ? repo.replace(/^https:\/\/github\.com\//, '').replace(/\.git$/, '') : ''
  const provider = repoProvider(repo)
  // The commit's page on its server, where the address says which kind it is (ADR 0044).
  const web = !github && repo ? repo.replace(/\.git$/, '') : ''
  const otherCommit = provider === 'gitlab' ? `${web}/-/commit/` : provider === 'gitea' || provider === 'forgejo' ? `${web}/commit/` : ''
  return {
    title,
    provider,
    repo: github || repoLabel(repo),
    branch: d.source.branch || d.config.source.branch || '',
    sha: d.source.commit ? shortSha(d.source.commit) : '',
    commitUrl: !d.source.commit ? '' : github ? `https://github.com/${github}/commit/${d.source.commit}` : otherCommit ? otherCommit + d.source.commit : '',
    image: !d.source.commit ? image : '',
    fromRepo: !!(d.source.commit || repo),
  }
}

/** A folder of a repository on its server: how people name it, and its page where the address says which kind it is. */
export function repoFolder(repo: string, dir: string | undefined, ref: string | undefined): { label: string; url: string } {
  const github = /github\.com|^[\w.-]+\/[\w.-]+$/.test(repo) ? repo.replace(/^https:\/\/github\.com\//, '').replace(/\.git$/, '') : ''
  const path = (dir ?? '').replace(/^\/+|\/+$/g, '')
  const label = [github || repoLabel(repo), path].filter(Boolean).join('/')
  const provider = repoProvider(repo)
  const base = github ? `https://github.com/${github}/tree/` : provider === 'gitlab' ? `${repo.replace(/\.git$/, '')}/-/tree/` : provider === 'gitea' || provider === 'forgejo' ? `${repo.replace(/\.git$/, '')}/src/commit/` : ''
  return { label, url: base && ref ? `${base}${ref}${path && `/${path}`}` : github ? `https://github.com/${github}` : '' }
}
