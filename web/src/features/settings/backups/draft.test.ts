import { expect, test } from 'vitest'
import { REDACTED, type BackupTarget } from '@/lib/types'
import { draftOf, endpointOf, hasSecret, isReady, isUnusual, movesFrom, needsTrust, targetOf, withProvider } from './draft'

const box: BackupTarget = {
  type: 'sftp',
  recipient: 'age1',
  prefix: 'servera',
  sftp: { host: 'u123456.your-storagebox.de', port: 23, user: 'u123456', password: REDACTED, hostKey: 'ssh-ed25519 AAAA' },
}
const r2: BackupTarget = { type: 's3', recipient: 'age1', s3: { endpoint: 'abc.r2.cloudflarestorage.com', bucket: 'backups', region: 'auto', accessKey: 'AK', secretKey: REDACTED } }

test('a stored target comes back as it was, its secret kept', () => {
  expect(targetOf(draftOf(box), box)).toEqual({ type: 'sftp', prefix: 'servera', sftp: { host: 'u123456.your-storagebox.de', port: 23, user: 'u123456', password: REDACTED, hostKey: 'ssh-ed25519 AAAA' } })
  expect(targetOf(draftOf(r2), r2)).toEqual({ type: 's3', prefix: undefined, s3: { endpoint: 'abc.r2.cloudflarestorage.com', bucket: 'backups', region: 'auto', accessKey: 'AK', secretKey: REDACTED } })
  expect(draftOf(box).password).toBe('')
  expect(isReady(draftOf(box), box)).toBe(true)
  expect(movesFrom(draftOf(box), box)).toBe(false)
})

test('a stored secret is for its own account only', () => {
  const other = { ...draftOf(box), host: 'u999999.your-storagebox.de' }
  expect(hasSecret(other, box)).toBe(false)
  expect(isReady(other, box)).toBe(false)
  expect(isReady({ ...other, password: 'new' }, box)).toBe(true)
  expect(hasSecret({ ...draftOf(box), auth: 'key' }, box)).toBe(false)
  expect(hasSecret({ ...draftOf(r2), bucket: 'another' }, r2)).toBe(true)
  expect(hasSecret({ ...draftOf(r2), accessKey: 'other' }, r2)).toBe(false)
})

test('a server is trusted once, for its host and port', () => {
  expect(needsTrust(draftOf(box))).toBe(false)
  expect(needsTrust({ ...draftOf(box), port: 22 })).toBe(true)
  expect(needsTrust({ ...draftOf(null), host: 'box' })).toBe(true)
  expect(needsTrust({ ...draftOf(null), host: 'box', insecure: true })).toBe(false)
  expect(needsTrust(draftOf(r2))).toBe(false)
})

test('another place is another account, folder or bucket', () => {
  expect(movesFrom({ ...draftOf(box), port: 22 }, box)).toBe(false)
  expect(movesFrom({ ...draftOf(box), prefix: 'elsewhere' }, box)).toBe(true)
  expect(movesFrom({ ...draftOf(r2), bucket: 'another' }, r2)).toBe(true)
  expect(movesFrom(draftOf(null), null)).toBe(false)
})

test('a provider brings its own port and forgets the one before', () => {
  const sftp = withProvider({ ...draftOf(null), host: 'u1.your-storagebox.de', user: 'u1' }, 'sftp')
  expect([sftp.port, sftp.host]).toEqual([22, ''])
  expect(withProvider(sftp, 'hetzner').port).toBe(23)
  expect(withProvider(sftp, 'sftp')).toBe(sftp)
  expect(targetOf({ ...withProvider(draftOf(null), 'aws'), where: ' eu-central-1 ', bucket: 'b', accessKey: 'k', secretKey: 's' }, null)).toMatchObject({
    type: 's3',
    prefix: 'servera',
    s3: { endpoint: 's3.eu-central-1.amazonaws.com', region: 'eu-central-1' },
  })
})

test('an endpoint says by itself whether it speaks HTTPS', () => {
  expect(endpointOf('http://minio.lan:9000/')).toEqual({ where: 'minio.lan:9000', insecure: true })
  expect(endpointOf('HTTPS://s3.example.com')).toEqual({ where: 's3.example.com', insecure: false })
  // Written without one, it changes nothing that was chosen by hand.
  expect(endpointOf('minio.lan:9000')).toEqual({ where: 'minio.lan:9000' })
})

test('what is not as usual is shown', () => {
  expect(isUnusual(draftOf(null))).toBe(false)
  expect(isUnusual(draftOf(r2))).toBe(false)
  expect(isUnusual({ ...draftOf(null), insecure: true })).toBe(true)
  expect(isUnusual({ ...draftOf(null), prefix: 'elsewhere' })).toBe(true)
})
