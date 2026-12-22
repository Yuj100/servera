import type { BackupTarget } from '@/lib/types'

/**
 * The places backups are usually copied to. Picking one fills in what it always uses (the port, the
 * endpoint's shape), so only the account's own details are asked for. "Other" keeps every field.
 */
export type ProviderID = 'hetzner' | 'sftp' | 'aws' | 'backblaze' | 'r2' | 'wasabi' | 's3'

export interface Provider {
  id: ProviderID
  name: string
  kind: 'sftp' | 's3'
  /** For the ones whose name does not say it. */
  note?: string
}

export const PROVIDERS: Provider[] = [
  { id: 'hetzner', name: 'Hetzner Storage Box', kind: 'sftp' },
  { id: 'backblaze', name: 'Backblaze B2', kind: 's3' },
  { id: 'r2', name: 'Cloudflare R2', kind: 's3' },
  { id: 'aws', name: 'Amazon S3', kind: 's3' },
  { id: 'wasabi', name: 'Wasabi', kind: 's3' },
  { id: 'sftp', name: 'Another SFTP Server', kind: 'sftp', note: 'Any machine you reach over SSH' },
  { id: 's3', name: 'Another S3 Storage', kind: 's3', note: 'MinIO, Scaleway, DigitalOcean Spaces…' },
]

export const providerByID = (id: ProviderID) => PROVIDERS.find((p) => p.id === id)!

/** A Storage Box's SFTP port; its user is the box's name, the first part of its host. */
export const STORAGE_BOX_PORT = 23
export const storageBoxUser = (host: string) => /^(u\d+)(-sub\d+)?\.your-storagebox\.de$/i.exec(host.trim())?.[0].split('.')[0]

/** The S3 endpoint a provider's region (or Cloudflare account ID) makes. */
export function s3Endpoint(id: ProviderID, value: string): string {
  const v = value.trim()
  switch (id) {
    case 'aws':
      return `s3.${v}.amazonaws.com`
    case 'backblaze':
      return `s3.${v}.backblazeb2.com`
    case 'r2':
      return `${v}.r2.cloudflarestorage.com`
    case 'wasabi':
      return `s3.${v}.wasabisys.com`
    default:
      return v
  }
}

/** The provider a saved target was most likely made with, and the value its endpoint came from. */
export function guessProvider(t: BackupTarget): { id: ProviderID; value: string } {
  if (t.type === 'sftp') return { id: /\.your-storagebox\.de$/i.test(t.sftp?.host ?? '') ? 'hetzner' : 'sftp', value: '' }
  const e = t.s3?.endpoint ?? ''
  const shapes: Array<[ProviderID, RegExp]> = [
    ['aws', /^s3\.([^.]+)\.amazonaws\.com$/],
    ['backblaze', /^s3\.([^.]+)\.backblazeb2\.com$/],
    ['r2', /^([^.]+)\.r2\.cloudflarestorage\.com$/],
    ['wasabi', /^s3\.([^.]+)\.wasabisys\.com$/],
  ]
  for (const [id, re] of shapes) {
    const m = re.exec(e)
    if (m) return { id, value: m[1] }
  }
  return { id: 's3', value: e }
}

/** A saved target in words: whose storage it is, and which part of it. */
export function describeTarget(t: BackupTarget): { name: string; detail: string } {
  const id = guessProvider(t).id
  const folder = t.prefix ? `/${t.prefix.replace(/^\/+/, '')}` : ''
  const { name } = providerByID(id)
  if (t.type === 'sftp' && t.sftp) return { name: id === 'sftp' ? t.sftp.host : name, detail: `${t.sftp.user}@${t.sftp.host}${folder}` }
  if (t.type === 's3' && t.s3) return { name: id === 's3' ? t.s3.endpoint : name, detail: `${t.s3.bucket}${folder}` }
  return { name, detail: '' }
}
