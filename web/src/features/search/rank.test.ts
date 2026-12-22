import { expect, test } from 'vitest'
import { fold, oneSlip } from '@/lib/fold'
import { fit, rank, type Named } from './rank'

const names = (query: string, items: Array<string | Named>) => rank(query, items.map((i) => (typeof i === 'string' ? { name: i } : i))).map((i) => i.name)

test('puts the exact name first, then names that start with it, then words, then the inside of words', () => {
  expect(names('api', ['rapid', 'storefront-api', 'api-gateway', 'api'])).toEqual(['api', 'api-gateway', 'storefront-api', 'rapid'])
})

test('nearness decides between equals and never against a better fit', () => {
  expect(names('api', [{ name: 'api', where: 'far' }, { name: 'api-gateway', near: 99 }])).toEqual(['api', 'api-gateway'])
  const found = rank('api', [{ name: 'api', where: 'far' }, { name: 'api', where: 'here', near: 60 }])
  expect(found.map((i) => i.where)).toEqual(['here', 'far'])
})

test('of two that start the same, the shorter comes first; equal ones keep their order', () => {
  expect(names('post', ['postgres-replica', 'postgres'])).toEqual(['postgres', 'postgres-replica'])
  expect(rank('x', [{ name: 'x', id: 1 }, { name: 'x', id: 2 }]).map((i) => i.id)).toEqual([1, 2])
})

test('finds a thing by what else it is called, below a name that starts the same', () => {
  const twoStep = { name: 'Two-step sign-in', words: '2fa mfa totp authenticator' }
  expect(names('2fa', [twoStep, '2fa-service'])).toEqual(['2fa-service', 'Two-step sign-in'])
  expect(names('authen', [twoStep])).toEqual(['Two-step sign-in'])
  // What can be seen to fit comes before what has to be known.
  expect(names('mfa', [twoStep, 'mail-mfa', 'commfa'])).toEqual(['mail-mfa', 'Two-step sign-in', 'commfa'])
})

test('every word has to be there, wherever it is said', () => {
  const api = { name: 'api', where: 'Storefront' }
  expect(names('storefront api', [api, { name: 'api', where: 'Blog' }, 'storefront-api'])).toEqual(['storefront-api', 'api'])
  expect(names('api store', [api])).toEqual(['api'])
  expect(names('api blog', [api])).toEqual([])
})

test('a part of something is not found by the name of that thing alone', () => {
  const logs = { name: 'Logs', where: 'api', within: 'Storefront', part: true }
  expect(names('api', [logs, 'api'])).toEqual(['api'])
  expect(names('storefront', [logs])).toEqual([])
  expect(names('api logs', [logs, { ...logs, where: 'web' }])).toEqual(['Logs'])
  expect(names('storefront logs', [logs])).toEqual(['Logs'])
})

test('what belongs to the thing typed in full comes first, however near the others are', () => {
  const logs = (...of: string[]) => ({ name: 'Logs', where: of[0], within: of[1], of, part: true })
  const first = (query: string, ...items: Named[]) => rank(query, items)[0].of?.join(' in ')
  expect(first('api logs', { ...logs('api-gateway', 'shop'), near: 80 }, logs('api', 'docs'))).toBe('api in docs')
  expect(first('shop logs', logs('api', 'shop'), logs('shop'))).toBe('shop')
  // The name alone means the thing, whatever else has those words.
  expect(names('shop api', [{ name: 'Open api-shop.example.com', where: 'api', of: ['api', 'shop'], near: 80, part: true }, { name: 'api', where: 'shop', of: ['shop'], near: 78 }])).toEqual(['api', 'Open api-shop.example.com'])
})

test('another word for it counts like its name when it can be seen in there', () => {
  expect(names('deploy', ['Pre-deploy command', { name: 'Redeploy', words: 'deploy restart' }, 'Deployments'])).toEqual(['Deployments', 'Redeploy', 'Pre-deploy command'])
})

test('a part of what is neither open nor named comes after what fits by itself', () => {
  const memory = { name: 'Memory', where: 'api', part: true, far: true }
  expect(names('memory', [memory, 'memory-game', 'shared-memory'])).toEqual(['memory-game', 'shared-memory', 'Memory'])
  expect(names('memory', [memory])).toEqual(['Memory'])
})

test('what a thing is finds all of its kind', () => {
  const volume = (name: string) => ({ name, is: 'volume' })
  expect(names('volume', [volume('uploads'), 'volume-mounter', volume('pgdata'), 'web'])).toEqual(['pgdata', 'uploads', 'volume-mounter'])
  expect(names('volume up', [volume('uploads'), volume('pgdata')])).toEqual(['uploads'])
})

test('writes names the way people do not: capitals, dashes, accents, one word or two', () => {
  expect(fold('Storefront_API  v2')).toBe('storefront api v2')
  expect(fold('İşlem-ığüşöç')).toBe('islem igusoc')
  expect(names('STOREFRONT API', ['storefront-api'])).toEqual(['storefront-api'])
  expect(names('storefrontapi', ['storefront-api'])).toEqual(['storefront-api'])
  expect(names('odeme', ['ödeme'])).toEqual(['ödeme'])
  expect(names('two step', [{ name: 'Two-step sign-in' }])).toEqual(['Two-step sign-in'])
})

test('guesses from letters only when nothing else fits', () => {
  expect(names('pg', ['postgres', 'web'])).toEqual(['postgres'])
  expect(names('sa', ['storefront-api', 'web'])).toEqual(['storefront-api'])
  expect(names('wrk', ['worker', 'network'])).toEqual(['worker'])
  // Scattered letters are no match.
  expect(names('cron', ['cluster-registry-monitoring-agent'])).toEqual([])
  expect(names('ap', ['api', 'app', 'apex', 'alpha'])).toEqual(['api', 'app', 'apex'])
})

test('forgives one slip when nothing else fits', () => {
  expect(names('postgers', ['postgres', 'web'])).toEqual(['postgres'])
  expect(names('memroy', [{ name: 'Limits', words: 'memory cpu' }])).toEqual(['Limits'])
  expect(names('stagging', ['staging'])).toEqual(['staging'])
  expect(names('wbe', ['web'])).toEqual([]) // three letters are too few to guess from
  expect([oneSlip('abcd', 'abdc'), oneSlip('abcd', 'abxd'), oneSlip('abcd', 'abd'), oneSlip('abcd', 'dcba')]).toEqual([true, true, true, false])
})

test('nothing typed finds nothing', () => {
  expect(names('', ['api'])).toEqual([])
  expect(names(' - ', ['api'])).toEqual([])
  expect(fit('', { name: 'api' })).toBe(0)
})
