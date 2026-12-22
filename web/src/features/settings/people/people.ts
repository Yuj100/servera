import type { Member, Role } from '@/lib/types'

export const ROLES: Array<{ role: Role; label: string; hint: string }> = [
  { role: 'viewer', label: 'Viewer', hint: 'Sees projects, logs and usage, not variables; changes nothing' },
  { role: 'member', label: 'Member', hint: 'Deploys, and changes services, variables and domains' },
  { role: 'admin', label: 'Admin', hint: 'Also invites people and changes project settings' },
  { role: 'owner', label: 'Owner', hint: 'Everything, including deleting projects and the workspace' },
]
export const roleLabel = (r: Role) => ROLES.find((x) => x.role === r)?.label ?? r
/** Owners give every role; admins never make an owner. */
export const rolesFor = (mine?: Role) => ROLES.filter((r) => mine === 'owner' || r.role !== 'owner')

const rank = (r: Role) => ROLES.length - ROLES.findIndex((x) => x.role === r)

/** You first, then by what each may do, then by name; accounts that cannot sign in last. */
export function inOrder(members: Member[], me?: string): Member[] {
  return [...members].sort(
    (a, b) =>
      Number(b.userId === me) - Number(a.userId === me) ||
      Number(!!a.disabled) - Number(!!b.disabled) ||
      rank(a.role) - rank(b.role) ||
      (a.name || a.email).localeCompare(b.name || b.email),
  )
}

/** The names that more than one person has: their rows say the email too. */
export function sharedNames(members: Member[]): Set<string> {
  const seen = new Set<string>()
  return new Set(members.map((m) => m.name).filter((n) => n && (seen.has(n) || !seen.add(n))))
}

/** What a person may do to another: owners manage everyone, admins everyone but owners. */
export const mayManage = (mine: Role | undefined, theirs: Role) => mine === 'owner' || (mine === 'admin' && theirs !== 'owner')
