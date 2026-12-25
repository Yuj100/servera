import { readFileSync } from 'node:fs'
import { afterEach, describe, expect, it } from 'vitest'
import { dropped, given, PackError, type Entry } from './dropped'
import { besideLeft, fileLeft, folderLeft, holdsKey, Ignore, MOST, namesOnly, pack, readEnv, startsAsKey } from './pack'

// Read, not imported: the image's build has web/ alone, and checks the types of the tests as well.
const vectors = JSON.parse(readFileSync(new URL('../../../internal/plan/vectors.json', import.meta.url), 'utf8')) as {
  files: Record<string, string>
  folders: Record<string, string>
  beside: { folder: string; files: string[]; why: string }[]
  keys: Record<string, boolean>
  starts: Record<string, boolean>
  env: Record<string, string>
  values: { env: string; is: Record<string, string> }[]
  ignore: { files: Record<string, string>; paths: Record<string, boolean> }[]
}

type Folder = { [name: string]: string | Folder }

const folder = (name: string, of: Folder): Entry => ({
  name,
  list: () => Promise.resolve(Object.entries(of).map(([n, v]) => (typeof v === 'string' ? { name: n, file: () => Promise.resolve(new File([v], n)) } : folder(n, v)))),
})

/** Reads a tar.gz back: the long names of its extra headers too. */
async function unpack(b: Blob): Promise<Record<string, string>> {
  const raw = new Uint8Array(await new Response(b.stream().pipeThrough(new DecompressionStream('gzip'))).arrayBuffer())
  const out: Record<string, string> = {}
  const text = (from: number, to: number) => new TextDecoder().decode(raw.subarray(from, to)).replace(/\0.*$/s, '')
  let long: string | undefined
  for (let at = 0; raw[at]; ) {
    const size = parseInt(text(at + 124, at + 136), 8)
    const sum = raw.subarray(at, at + 512).reduce((a, x, i) => a + (i >= 148 && i < 156 ? 32 : x), 0)
    expect(parseInt(text(at + 148, at + 156), 8)).toBe(sum)
    const body = new TextDecoder().decode(raw.subarray(at + 512, at + 512 + size))
    if (text(at + 156, at + 157) === 'x') long = /^\d+ path=(.*)\n$/s.exec(body)?.[1]
    else {
      out[long ?? text(at, at + 100)] = body
      long = undefined
    }
    at += 512 + Math.ceil(size / 512) * 512
  }
  expect(raw.length % 512).toBe(0)
  return out
}

describe('the rules are the server’s', () => {
  it.each(Object.entries(vectors.files))('file %j: %s', (path, why) => expect(fileLeft(path) ?? '').toBe(why))
  it.each(Object.entries(vectors.folders))('folder %j: %s', (path, why) => expect(folderLeft(path) ?? '').toBe(why))
  it.each(vectors.beside)('$folder beside $files: $why', ({ folder, files, why }) => expect(besideLeft(folder, files) ?? '').toBe(why))
  it.each(Object.entries(vectors.keys))('a key in %j: %s', (text, is) => expect(holdsKey(text)).toBe(is))
  it.each(Object.entries(vectors.starts))('a key that begins %j: %s', (text, is) => expect(startsAsKey(text)).toBe(is))
  it.each(Object.entries(vectors.env))('of %j', (text, names) => expect(namesOnly(text)).toBe(names))
  it.each(vectors.values)('the values of $env', ({ env, is }) => expect(Object.fromEntries(readEnv(env))).toEqual(is))
  it.each(vectors.ignore)('$files', ({ files, paths }) => {
    const ignore = new Ignore()
    for (const [path, text] of Object.entries(files)) if (text) ignore.add(path.replace(/\/?\.gitignore$/, ''), text)
    const leaves = (path: string) => path.split('/').some((_, i, parts) => ignore.has(parts.slice(0, i + 1).join('/'), i + 1 < parts.length))
    expect(Object.fromEntries(Object.keys(paths).map((p) => [p, leaves(p)]))).toEqual(paths)
  })
  // Git on a Mac and on Windows would never have shown these, so the person counts on them staying.
  it('keeps back in either case and takes back only as written', () => {
    const [mac, linux] = [new Ignore(true), new Ignore()]
    for (const one of [mac, linux]) one.add('', '/Secrets.json\nPrivate/\n*.PEM\nDump-?.sql\nx[!a]\n*.md\n!README.md\n')
    const all = ['secrets.json', 'Secrets.json', 'a/key.pem', 'dump-1.SQL', 'xA', 'readme.md', 'README.md', 'xa', 'a/secrets.json', 'my-secrets.json']
    expect(all.filter((p) => mac.has(p, false))).toEqual(all.slice(0, 6))
    expect(all.filter((p) => linux.has(p, false))).toEqual(['Secrets.json', 'xA', 'readme.md'])
    expect([mac.has('web/private', true), mac.has('private', false)]).toEqual([true, false])
  })
})

describe('pack', () => {
  const most = { ...MOST }
  afterEach(() => void Object.assign(MOST, most))

  it('packs what an app is made of and says what stayed', async () => {
    const seen: string[] = []
    const packed = await pack(
      folder('shop', {
        'package.json': '{}',
        'index.js': 'listen()',
        '.gitignore': 'uploads/\n*.log\n',
        'debug.log': 'x',
        uploads: { 'a.png': 'x' },
        node_modules: { express: { 'index.js': 'x' } },
        '.git': { HEAD: 'x' },
        '.DS_Store': 'x',
        '.env': 'STRIPE_KEY=sk_live_1\nPORT=4000\nDATABASE_URL="postgres://u:p@db.example.com/shop"\n',
        '.env.local': 'STRIPE_KEY=sk_test_2\n',
        '.env.development': 'STRIPE_KEY=sk_dev\nDEV_ONLY=1\n',
        '.env.example': 'STRIPE_KEY=\n',
        config: { 'master.key': 'abc\n', 'cert.pem': '-----BEGIN CERTIFICATE-----', 'key.pem': '-----BEGIN PRIVATE KEY-----', deploy_key: '-----BEGIN OPENSSH PRIVATE KEY-----' },
        env: { 'pyvenv.cfg': 'x', bin: { python: 'x' } },
        ['a'.repeat(60)]: { ['b'.repeat(60) + '.txt']: 'long' },
        'günlük.txt': 'accents',
        empty: {},
        'zero.txt': '',
      }),
      { onProgress: (p) => seen.push(p.step) },
    )
    const files = await unpack(packed.body)
    expect(files).toEqual({
      'package.json': '{}',
      'index.js': 'listen()',
      '.gitignore': 'uploads/\n*.log\n',
      '.env': 'STRIPE_KEY=[kept]\nPORT=4000\nDATABASE_URL=postgres://\n',
      '.env.local': 'STRIPE_KEY=[kept]\n',
      '.env.development': 'STRIPE_KEY=[kept]\nDEV_ONLY=1\n',
      '.env.example': 'STRIPE_KEY=\n',
      'config/cert.pem': '-----BEGIN CERTIFICATE-----',
      [`${'a'.repeat(60)}/${'b'.repeat(60)}.txt`]: 'long',
      'günlük.txt': 'accents',
      'zero.txt': '',
    })
    expect(packed.name).toBe('shop')
    expect(packed.env).toEqual({ '': { STRIPE_KEY: 'sk_test_2', PORT: '4000', DATABASE_URL: 'postgres://u:p@db.example.com/shop', RAILS_MASTER_KEY: 'abc' } })
    expect(Object.fromEntries(packed.left.map((l) => [l.path, l.why]))).toEqual({
      '.env': 'secret',
      '.env.local': 'secret',
      '.env.development': 'secret',
      '.git/': 'history',
      'config/deploy_key': 'secret',
      'config/key.pem': 'secret',
      'config/master.key': 'secret',
      'debug.log': 'ignored',
      'env/': 'installed',
      'node_modules/': 'installed',
      'uploads/': 'ignored',
    })
    expect(seen).toContain('pack')
  })

  it('packs a large file whole', async () => {
    const body = 'x'.repeat(9_000_001)
    expect((await unpack((await pack(folder('a', { 'big.txt': body }))).body))['big.txt']).toHaveLength(body.length)
  })

  it('gives up on a folder that holds more than an app', async () => {
    MOST.files = 3
    await expect(pack(folder('home', { 'a.js': '', videos: { a: '', b: '', c: '' } }))).rejects.toThrow('This folder holds more than 3 files, most of it in videos.')
    Object.assign(MOST, most, { bytes: 10 })
    await expect(pack(folder('home', { 'a.js': 'x'.repeat(11) }))).rejects.toThrow(/^This folder holds more than 10 B\. /)
  })

  it('stops when it is told to, and when a file is gone', async () => {
    const stop = new AbortController()
    stop.abort()
    await expect(pack(folder('a', { b: 'c' }), { signal: stop.signal })).rejects.toThrow()
    const gone = Object.assign(new File(['x'], 'a.js'), { slice: () => ({ arrayBuffer: () => Promise.reject(new Error('NotReadable')), text: () => Promise.reject(new Error('NotReadable')) }) })
    await expect(pack({ name: 'a', list: () => Promise.resolve([{ name: 'a.js', file: () => Promise.resolve(gone) }]) })).rejects.toThrow(PackError)
  })

  it('says at once that an album is not an app', async () => {
    const photo = { size: 30 << 20 } as Blob
    await expect(pack({ name: 'Holidays', list: () => Promise.resolve([{ name: 'a.jpg', file: () => Promise.resolve(photo) }]) })).rejects.toThrow('only pictures')
  })
})

it('reads values as an app reads them', () => {
  expect(readEnv(`A="x\\ny" # note\nB='a#b'\nC=a#b # note\nKEY="-----BEGIN\nabc==\n-----END"\nexport D = 1 \nE=\n`)).toEqual([
    ['A', 'x\ny'],
    ['B', 'a#b'],
    ['C', 'a#b'],
    ['KEY', '-----BEGIN\nabc==\n-----END'],
    ['D', '1'],
    ['E', ''],
  ])
})

describe('what a browser gives', () => {
  const file = (path: string) => Object.defineProperty(new File(['x'], path.split('/').pop()!), 'webkitRelativePath', { value: path.includes('/') ? path : '' })
  const names = async (e: Entry): Promise<unknown> => (e.list ? { [e.name]: await Promise.all((await e.list()).map(names)) } : e.name)

  it('makes a folder of what was chosen', async () => {
    const chosen = given([file('shop/a.js'), file('shop/lib/b.js'), file('shop/lib/c.js')])
    expect(chosen?.file).toBeUndefined()
    expect(await names(chosen!.folder!)).toEqual({ shop: ['a.js', { lib: ['b.js', 'c.js'] }] })
    expect(await names(given([file('index.html')])!.folder!)).toEqual({ '': ['index.html'] })
    expect(given([file('index.html')])?.file?.name).toBe('index.html')
    expect(given([])).toBeUndefined()
  })

  it('reads all pieces of a dropped folder', async () => {
    const leaf = (name: string) => ({ isFile: true, isDirectory: false, name, file: (ok: (f: File) => void) => ok(new File(['x'], name)) })
    const pieces = [[leaf('a'), leaf('b')], [leaf('c')], []]
    const dir = { isFile: false, isDirectory: true, name: 'shop', createReader: () => ({ readEntries: (ok: (e: unknown[]) => void) => ok(pieces.shift()!) }) }
    const data = (...entries: unknown[]) => ({ items: entries.map((e) => ({ kind: 'file', webkitGetAsEntry: () => e })), files: [new File(['x'], 'one')] }) as unknown as DataTransfer
    expect(await names(dropped(data(dir))!.folder!)).toEqual({ shop: ['a', 'b', 'c'] })
    const one = dropped(data(leaf('one')))
    expect(one?.file?.name).toBe('one')
    const two = dropped(data(leaf('a'), leaf('b')))
    expect(two?.file).toBeUndefined()
    expect(await names(two!.folder!)).toEqual({ '': ['a', 'b'] })
    expect(dropped(data())).toBeDefined()
  })
})
