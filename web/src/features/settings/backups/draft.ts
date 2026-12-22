// The form of a storage elsewhere: what is typed, and the target it makes.
import type { api } from '@/lib/api'
import { REDACTED, type BackupTarget } from '@/lib/types'
import { guessProvider, providerByID, s3Endpoint, STORAGE_BOX_PORT, type ProviderID } from './providers'

export interface Draft {
  provider: ProviderID
  /** The region, Cloudflare's account ID, or (for another S3 storage) the endpoint itself. */
  where: string
  host: string
  port: number
  user: string
  auth: 'password' | 'key'
  /** Secrets stay empty: what is stored is never sent back, and empty keeps it. */
  password: string
  privateKey: string
  hostKey: string
  /** The host and port hostKey was read from: a change asks again. */
  keyFor: string
  bucket: string
  region: string
  accessKey: string
  secretKey: string
  pathStyle: boolean
  prefix: string
  insecure: boolean
}

export function draftOf(current: BackupTarget | null): Draft {
  const guess = current ? guessProvider(current) : { id: 'hetzner' as ProviderID, value: '' }
  const s = current?.sftp
  const s3 = current?.s3
  return {
    provider: guess.id,
    where: guess.value,
    host: s?.host ?? '',
    port: s?.port || (s ? 22 : STORAGE_BOX_PORT),
    user: s?.user ?? '',
    auth: s?.privateKey ? 'key' : 'password',
    password: '',
    privateKey: '',
    hostKey: s?.hostKey ?? '',
    keyFor: s ? addressOf(s.host, s.port || 22) : '',
    bucket: s3?.bucket ?? '',
    region: s3?.region ?? '',
    accessKey: s3?.accessKey ?? '',
    secretKey: '',
    pathStyle: !!s3?.pathStyle,
    prefix: current ? (current.prefix ?? '') : 'servera',
    insecure: !!(s?.insecureIgnoreHostKey || s3?.insecure),
  }
}

/** Another provider: its port, and nothing that was only true of the one before. */
export const withProvider = (d: Draft, id: ProviderID): Draft => (d.provider === id ? d : { ...draftOf(null), provider: id, port: id === 'hetzner' ? STORAGE_BOX_PORT : 22 })

/** An endpoint as it was pasted: what stands before the address says whether it speaks HTTPS. */
export function endpointOf(typed: string): Partial<Draft> {
  const scheme = /^\s*(https?):\/\//i.exec(typed)
  return scheme ? { where: typed.slice(scheme[0].length).replace(/\/+\s*$/, ''), insecure: scheme[1].toLowerCase() === 'http' } : { where: typed }
}

/** Whether something under Advanced is not as it usually is: it is then open. */
export const isUnusual = (d: Draft) => d.insecure || d.pathStyle || (d.prefix !== 'servera' && d.prefix !== '')

export const addressOf = (host: string, port: number) => `${host.trim()}:${port}`
const isSFTP = (d: Draft) => providerByID(d.provider).kind === 'sftp'

/** Whether the server's key is still to be read from it and trusted, as ssh asks at the first connection. */
export const needsTrust = (d: Draft) => isSFTP(d) && !d.insecure && (!d.hostKey || d.keyFor !== addressOf(d.host, d.port))

/** Whether the stored secret still fits: it is the same account at the same place. */
export function hasSecret(d: Draft, current: BackupTarget | null): boolean {
  if (isSFTP(d)) {
    const s = current?.sftp
    return !!s && s.host === d.host.trim() && s.user === d.user.trim() && !!(d.auth === 'key' ? s.privateKey : s.password)
  }
  const s3 = current?.s3
  return !!s3?.secretKey && s3.endpoint === s3Endpoint(d.provider, d.where) && s3.accessKey === d.accessKey.trim()
}

/** Whether what is written keeps its copies somewhere else than the target it replaces. */
export function movesFrom(d: Draft, current: BackupTarget | null): boolean {
  if (!current) return false
  const place = (t: Pick<BackupTarget, 'type' | 'prefix' | 'sftp' | 's3'>) =>
    [t.type, (t.prefix ?? '').replace(/^\/+|\/+$/g, ''), t.sftp ? `${t.sftp.user}@${t.sftp.host.toLowerCase()}` : `${t.s3?.endpoint.toLowerCase()}/${t.s3?.bucket}`].join(' ')
  return place(targetOf(d, current)) !== place(current)
}

/** Whether everything a connection needs is there. */
export function isReady(d: Draft, current: BackupTarget | null): boolean {
  const secret = isSFTP(d) ? (d.auth === 'key' ? d.privateKey : d.password) : d.secretKey
  const place = isSFTP(d) ? [d.host, d.user] : [d.where, d.bucket, d.accessKey]
  return place.every((v) => v.trim()) && (!!secret.trim() || hasSecret(d, current))
}

export function targetOf(d: Draft, current: BackupTarget | null): Parameters<typeof api.putBackupTarget>[0] {
  const prefix = d.prefix.trim() || undefined
  const kept = hasSecret(d, current) ? REDACTED : undefined
  if (isSFTP(d)) {
    return {
      type: 'sftp',
      prefix,
      sftp: {
        host: d.host.trim(),
        port: d.port,
        user: d.user.trim(),
        password: d.auth === 'password' ? d.password || kept : undefined,
        privateKey: d.auth === 'key' ? d.privateKey || kept : undefined,
        hostKey: d.insecure ? undefined : d.hostKey.trim() || undefined,
        insecureIgnoreHostKey: d.insecure || undefined,
      },
    }
  }
  return {
    type: 's3',
    prefix,
    s3: {
      endpoint: s3Endpoint(d.provider, d.where),
      region: d.provider === 'r2' ? 'auto' : d.provider === 's3' ? d.region.trim() || undefined : d.where.trim(),
      bucket: d.bucket.trim(),
      accessKey: d.accessKey.trim(),
      secretKey: d.secretKey || kept || '',
      pathStyle: d.provider === 's3' ? d.pathStyle || undefined : undefined,
      insecure: d.insecure || undefined,
    },
  }
}
