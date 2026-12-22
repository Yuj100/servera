import { sourcesOf, type Source } from './sources'
import type { GitConnection, GitHubStatus } from './types'

/**
 * An account whose repositories a workspace may use (ADR 0042, 0044): a GitHub App installation, the
 * static GitHub token, or a GitLab, Gitea or Forgejo connection.
 */
export interface GitHubAccount {
  id: string // lowercase GitHub login, "@token", or "gitlab:<id>" / "gitea:<id>"
  label: string
  /** Where it is an account: GitHub, or the server's address. */
  detail: string
  logo: Source['logo']
}

export function githubAccounts(status: GitHubStatus | undefined, connections: GitConnection[] = []): GitHubAccount[] {
  return sourcesOf(status, connections, []).flatMap((s) => (s.account ? [{ id: s.account, label: s.name, detail: s.where, logo: s.logo }] : []))
}
