// How a bucket is reached: what an S3 client asks for, as it is or as the variables of a service here say it.
import type { BucketInfo } from '@/lib/types'

export interface BucketFact {
  name: string
  /** What a client's settings usually call it, after "S3_"; the bucket's own variable has the same name. */
  key: 'ENDPOINT' | 'PRIVATE_ENDPOINT' | 'BUCKET' | 'REGION' | 'ACCESS_KEY_ID' | 'SECRET_ACCESS_KEY'
  text: string
}

export type BucketWay = 'values' | 'references'

/** Those that this person may see: the keys are for those who may deploy. */
export function bucketFacts(service: string, b: BucketInfo, way: BucketWay): BucketFact[] {
  const all: Array<[string, BucketFact['key'], string | undefined]> = [
    ['Endpoint', 'ENDPOINT', b.endpoint],
    // Leads nowhere outside a service's private network, so it is no value for a client elsewhere (ADR 0127).
    ['Private endpoint', 'PRIVATE_ENDPOINT', way === 'references' ? b.privateEndpoint : undefined],
    ['Bucket', 'BUCKET', b.bucket],
    ['Region', 'REGION', b.region],
    ['Access key ID', 'ACCESS_KEY_ID', b.accessKeyId],
    ['Secret access key', 'SECRET_ACCESS_KEY', b.secretAccessKey],
  ]
  return all.flatMap(([name, key, text]) => (text ? [{ name, key, text: way === 'references' ? `\${{${service}.${key}}}` : text }] : []))
}

/** All of them as lines to paste: into the variables of a service here, or into a .env file anywhere else. */
export const bucketLines = (facts: BucketFact[]): string => [...facts.filter((f) => f.key !== 'PRIVATE_ENDPOINT').map((f) => `S3_${f.key}=${f.text}`), 'S3_FORCE_PATH_STYLE=true'].join('\n')
