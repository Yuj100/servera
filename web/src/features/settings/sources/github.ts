import type { GitHubStatus } from '@/lib/types'
import type { Installation } from '@/lib/sources'

// GitHub sends the browser back without saying which account was added: the ones known before
// leaving tell which one is new.
const KEY = 'servera.github.known'

/** GitHub installs the app on its owner's account only. */
export const isPrivate = (status: GitHubStatus) => status.configured && status.app?.public === false

/** Submits the app's manifest to GitHub, which takes it as a form (GitHub's manifest flow). */
export function postManifest(url: string, manifest: Record<string, unknown>) {
  const form = document.createElement('form')
  form.method = 'POST'
  form.action = url
  const input = document.createElement('input')
  input.type = 'hidden'
  input.name = 'manifest'
  input.value = JSON.stringify(manifest)
  form.appendChild(input)
  document.body.appendChild(form)
  form.submit()
}

export function rememberAccounts(status: GitHubStatus) {
  try {
    sessionStorage.setItem(KEY, JSON.stringify((status.installations ?? []).map((i) => i.id)))
  } catch {
    // Private mode: the new account is there, only not marked.
  }
}

/** The account that was not there before the trip to GitHub, once. */
export function newAccount(status: GitHubStatus): Installation | undefined {
  let known: number[] | null = null
  try {
    known = JSON.parse(sessionStorage.getItem(KEY) ?? 'null')
    sessionStorage.removeItem(KEY)
  } catch {
    return undefined
  }
  return known ? status.installations?.find((i) => !known.includes(i.id)) : undefined
}
