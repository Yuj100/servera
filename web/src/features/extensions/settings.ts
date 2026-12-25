import { isApiError } from '@/lib/api'
import type { Extension, ExtensionBuildServers, ExtensionPreview, ExtensionSetting } from '@/lib/extensions'
import { relativeTime } from '@/lib/format'

/** What was typed, by the setting's name; what is not in it was not touched. */
export type SettingDraft = Record<string, string>

/** How many build servers it may add, as it is typed. */
export type ServersDraft = Record<keyof ExtensionBuildServers, string>

export const draftOf = (s: ExtensionBuildServers | undefined): ServersDraft | undefined => s && { most: String(s.most), hourly: String(s.hourly) }
/** What is sent; nothing where it adds none. */
export const serversOf = (d: ServersDraft | undefined) => d && { most: Number(d.most), hourly: Number(d.hourly) }

/** What a setting still wants. One that is set and was not touched wants nothing. */
export const wants = (s: ExtensionSetting, draft: SettingDraft) => {
  const typed = draft[s.name] ?? s.value ?? ''
  return s.required && !typed.trim() && !(s.secret && s.set) && 'Required'
}

/** Settings that are added together, such as those of one provider. */
export const groupsOf = (settings: ExtensionSetting[]) => [...new Set(settings.flatMap((s) => s.group ?? []))]
export const filledGroups = (settings: ExtensionSetting[]) => groupsOf(settings.filter((s) => s.set))
/** Those of a group that is there; it wants all of them. */
export const settingsIn = (settings: ExtensionSetting[], group: string) => settings.filter((s) => s.group === group).map((s) => ({ ...s, required: true }))

/** What is sent: only what was typed and is new. A secret that was emptied again stays as it is, and a group that was taken out is emptied. */
export const changesOf = (settings: ExtensionSetting[], draft: SettingDraft, groups = groupsOf(settings)): Record<string, string> =>
  Object.fromEntries(settings.flatMap((s) => (s.group && !groups.includes(s.group) ? (s.set ? [[s.name, '']] : []) : s.name in draft && draft[s.name] !== (s.value ?? '') && (draft[s.name] || !s.secret) ? [[s.name, draft[s.name]]] : [])))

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

/** What one that leaves is doing. Nothing is taken back while it does not run, and nobody would know why it takes so long. */
export const leavingWords = (x: Pick<Extension, 'answers' | 'heardAt'>, now: number) =>
  x.answers ? 'taking back what it made' : x.heardAt ? `last heard from ${relativeTime(x.heardAt, now)}` : 'not heard from yet'
