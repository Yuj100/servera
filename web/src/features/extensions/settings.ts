import { isApiError } from '@/lib/api'
import type { Extension, ExtensionPreview, ExtensionSetting } from '@/lib/extensions'

/** What was typed, by the setting's name; what is not in it was not touched. */
export type SettingDraft = Record<string, string>

/** What a setting still wants. One that is set and was not touched wants nothing. */
export const wants = (s: ExtensionSetting, draft: SettingDraft) => {
  const typed = draft[s.name] ?? s.value ?? ''
  return s.required && !typed.trim() && !(s.secret && s.set) && 'Required'
}

/** What is sent: only what was typed and is new. A secret that was emptied again stays as it is. */
export const changesOf = (settings: ExtensionSetting[], draft: SettingDraft): Record<string, string> =>
  Object.fromEntries(settings.flatMap((s) => (s.name in draft && draft[s.name] !== (s.value ?? '') && (draft[s.name] || !s.secret) ? [[s.name, draft[s.name]]] : [])))

/** The preview that came with a refusal because it is no longer what was agreed to; true without one. */
export function changedPreview(err: unknown): ExtensionPreview | true | undefined {
  if (!isApiError(err) || err.status !== 409 || err.code !== 'changed') return undefined
  const { body } = err
  return body && typeof body === 'object' && 'preview' in body && body.preview ? (body.preview as ExtensionPreview) : true
}

/** What the server found wrong with single settings, by their names. */
export function wrongSettings(err: unknown): Record<string, string> | undefined {
  const body = isApiError(err) ? err.body : undefined
  const fields = body && typeof body === 'object' && 'fields' in body ? body.fields : undefined
  return fields && typeof fields === 'object' && Object.keys(fields).length > 0 ? (fields as Record<string, string>) : undefined
}

/** One that asks for nothing in a project is given none. */
export const asksForProjects = (x: Pick<Extension, 'permissions'>) => x.permissions.some((p) => p.projects)

/** In development it has no address that it is from. */
export const versionLine = (x: Pick<Extension, 'version' | 'standing'>) => `Version ${x.version}, ${x.standing.from ? `from ${x.standing.from}` : 'in development'}`
