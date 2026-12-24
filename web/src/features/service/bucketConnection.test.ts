import { describe, expect, it } from 'vitest'
import type { BucketInfo } from '@/lib/types'
import { bucketFacts, bucketLines } from './bucketConnection'

const bucket = { endpoint: 'https://s3.apps.acme.dev', privateEndpoint: 'http://s3.storage.servera.internal', bucket: 'uploads-k3x9', region: 'servera', accessKeyId: 'GK1', secretAccessKey: 's3cret' } as BucketInfo

describe('how a bucket is reached', () => {
  it('is what a client asks for, or a reference to it', () => {
    expect(bucketFacts('Uploads', bucket, 'values').map((f) => [f.name, f.text])).toEqual([
      ['Endpoint', 'https://s3.apps.acme.dev'],
      ['Bucket', 'uploads-k3x9'],
      ['Region', 'servera'],
      ['Access key ID', 'GK1'],
      ['Secret access key', 's3cret'],
    ])
    const references = bucketFacts('Uploads', bucket, 'references').map((f) => f.text)
    expect(references).toContain('${{Uploads.SECRET_ACCESS_KEY}}')
    expect(references).toContain('${{Uploads.PRIVATE_ENDPOINT}}')
  })
  it('has no keys for whoever may not see them', () => {
    const { accessKeyId: _a, secretAccessKey: _s, ...seen } = bucket
    expect(bucketFacts('Uploads', seen as BucketInfo, 'values').map((f) => f.name)).toEqual(['Endpoint', 'Bucket', 'Region'])
  })
  it('is copied as lines, with the one setting most clients need', () => {
    expect(bucketLines(bucketFacts('Uploads', bucket, 'references'))).toBe(
      [
        'S3_ENDPOINT=${{Uploads.ENDPOINT}}',
        'S3_BUCKET=${{Uploads.BUCKET}}',
        'S3_REGION=${{Uploads.REGION}}',
        'S3_ACCESS_KEY_ID=${{Uploads.ACCESS_KEY_ID}}',
        'S3_SECRET_ACCESS_KEY=${{Uploads.SECRET_ACCESS_KEY}}',
        'S3_FORCE_PATH_STYLE=true',
      ].join('\n'),
    )
  })
})
