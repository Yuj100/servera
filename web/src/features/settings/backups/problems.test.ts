import { expect, test } from 'vitest'
import { answerOf, storageFault, storageProblem, storageReason } from './problems'

test('what storages answer, as Go and S3 write it', () => {
  const says = (answer: string) => storageProblem(answer)?.summary
  expect(says('ssh u1.your-storagebox.de:23: ssh: handshake failed: ssh: unable to authenticate, attempted methods [none password], no supported methods remain')).toBe('It refuses this user or password')
  expect(says('ssh box:23: ssh: handshake failed: sftp host key does not match the pinned key')).toBe('It shows another identity than the one you trusted')
  expect(says('sftp private key: ssh: no key found')).toBe('The private key cannot be read')
  expect(says('connect box:23: dial tcp: lookup box: no such host')).toBe('There is no server with this name')
  expect(says('connect box:22: dial tcp 10.0.0.1:22: connect: connection refused')).toBe('It refuses the connection')
  expect(says('connect box:22: dial tcp 10.0.0.1:22: i/o timeout')).toBe('It does not answer')
  expect(says('sftp mkdir: permission denied')).toBe('The user may not write to this folder')
  expect(says('s3 put x: The specified bucket does not exist')).toBe('There is no bucket with this name')
  expect(says('s3 put x: The Access Key Id you provided does not exist in our records.')).toBe('It does not know this access key')
  expect(says('s3 put x: The request signature we calculated does not match the signature you provided. Check your key and signing method.')).toBe('The secret key is not the one of this access key')
  expect(says('s3 put x: Access Denied.')).toBe('The key may not use this bucket')
  expect(says("s3 put x: The authorization header is malformed; the region 'eu-west-1' is wrong; expecting 'eu-central-1'")).toBe('The bucket is in eu-central-1')
  expect(says('s3 put x: Please reduce your request rate.')).toBe('It is too busy right now')
  expect(says('s3 put x: 507 Insufficient Storage')).toBeUndefined()
})

test('the answer without the words before it', () => {
  expect(answerOf('the target did not pass the write/read test: s3 put x: Access Denied.')).toBe('s3 put x: Access Denied.')
  expect(answerOf("could not read the server's host key: dial tcp: i/o timeout")).toBe('dial tcp: i/o timeout')
  expect(answerOf('Servera did not answer')).toBe('Servera did not answer')
})

test('the reason alone, where nothing before it names the storage', () => {
  expect(storageReason('connect box:22: i/o timeout')).toBe('The storage does not answer. Check the address, and that it lets this server in.')
  expect(storageReason('s3 put x: The specified bucket does not exist')).toBe('There is no bucket with this name. Create it there first, or check its name and region.')
  expect(storageReason('x509: certificate has expired')).toMatch(/^The storage’s certificate is not valid\. /)
  expect(storageReason('s3 put x: Please reduce your request rate.')).toBe('The storage is too busy right now.')
  expect(storageReason('507 Insufficient Storage')).toBe('507 Insufficient Storage')
  expect(storageFault('connect box:22: i/o timeout')).toBe('The storage does not answer')
  expect(storageFault('s3 put x: 507 Insufficient Storage')).toBe('507 Insufficient Storage')
  expect(storageReason('upload 00000001000000000000003E: s3 put wal/e/s/00000001000000000000003E: 507 Insufficient Storage')).toBe('507 Insufficient Storage')
  expect(storageReason('binlog.000002: sftp write: connection lost')).toBe('sftp write: connection lost')
})
