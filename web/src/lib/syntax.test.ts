import { expect, it } from 'vitest'
import { tokens, type Lang } from './syntax'

const LANGS: Lang[] = ['shell', 'json', 'yaml', 'env', 'headers', 'header-list', 'sql', 'mongo', 'xml', 'markdown', 'value', 'output']
/** The coloured parts, as kind:text. */
const read = (text: string, lang: Lang) => tokens(text, lang).filter((t) => t.kind).map((t) => `${t.kind}:${t.text}`)

const SAMPLES = [
  '',
  '\n\n',
  'node server.js --port=3000 && PORT=80 exec "a b" | tee $LOG # note',
  '{"a": [1, -2.5e3, true], "b": "x\\"y", "c": ${{COUNT}}}',
  '{"open": "never closed',
  'services:\n  web:\n    image: "nginx:${TAG}" # note\n    ports: [80, *a]\n  - - x',
  '# note\nexport A=1\nB="two\nlines" # after\nC=\'x\'\nD: 4\nnonsense\nE=${{Postgres.DATABASE_URL}}?a=${{A}}${{B}}',
  'Authorization: Bearer ${{TOKEN}}\nX-Retry: 3\nbroken',
  "select id, 'it''s' from users where a = 1 -- note",
  '<a href="x">text</a><!-- note',
  '…, "name": "Item 1" }, { "id": 2, "na…',
  'A: b, c, X-Team: shop',
  '## Title\n- `a` b https://x.y/z',
  'postgres://user:p@ss@host:5432/db?sslmode=disable&x=1#y',
  '-----BEGIN KEY-----\nabc==\n-----END KEY-----\n\\',
]

it('never changes the text, whatever it is read as', () => {
  for (const lang of LANGS) {
    for (const text of SAMPLES) expect(tokens(text, lang).map((t) => t.text).join('')).toBe(text)
    // Text as it is while it is typed: cut anywhere, and in any order.
    const all = SAMPLES.join('\n')
    for (let i = 0; i < all.length; i += 3) expect(tokens(all.slice(i, i + 90), lang).map((t) => t.text).join('')).toBe(all.slice(i, i + 90))
  }
})

it('keeps a reference whole in every language', () => {
  for (const lang of LANGS) {
    for (const text of ['x ${{Postgres.DATABASE_URL}} y', '"${{A}}${{B}}"', 'A=${{ shared.KEY }}', '{"a": ${{N}}}', "'${{A}}"]) {
      expect(tokens(text, lang).filter((t) => t.kind === 'reference').map((t) => t.text)).toEqual(text.match(/\$\{\{.*?\}\}/g))
    }
  }
})

it('reads a command', () => {
  expect(read('sudo npm run build --mode=prod && PORT=80 node "my app.js"', 'shell')).toEqual(['key:sudo', 'key:npm', 'literal:--mode', 'punct:=', 'punct:&&', 'literal:PORT', 'punct:=', 'number:80', 'key:node', 'string:"my app.js"'])
  expect(read('curl -fsS http://localhost:3000/health', 'shell')).toEqual(['key:curl', 'literal:-fsS', 'key:http', 'punct:://', 'punct::', 'number:3000'])
  expect(read('echo $HOME/a#b # note', 'shell')).toEqual(['key:echo', 'variable:$HOME', 'comment:# note'])
  expect(read('a \\\n  b\nc', 'shell')).toEqual(['key:a', 'key:c'])
})

it('reads a .env file', () => {
  expect(read('# all\nPORT=3000\nexport KEY="a\nB=c"\nCOLOR=#fff # white\nON=true', 'env')).toEqual([
    'comment:# all', 'key:PORT', 'punct:=', 'number:3000', 'literal:export ', 'key:KEY', 'punct:=', 'string:"a\nB=c"', 'key:COLOR', 'punct:=', 'comment: # white', 'key:ON', 'punct:=', 'literal:true',
  ])
  expect(read(`A='{"on": true}'\nB=\${{Db.URL}}?ssl=1`, 'env')).toEqual([
    'key:A', "punct:='{", 'key:"on"', 'punct::', 'literal:true', "punct:}'", 'key:B', 'punct:=', 'reference:${{Db.URL}}', 'punct:?', 'literal:ssl', 'punct:=',
  ])
  // A dollar in a password is a dollar: only ${{…}} leads elsewhere.
  expect(read('PASS=pa$$word', 'env')).toEqual(['key:PASS', 'punct:='])
})

it('tells what one value is', () => {
  expect(read('{"job": "x"}', 'value')).toEqual(['punct:{', 'key:"job"', 'punct::', 'string:"x"', 'punct:}'])
  expect(read(' 42 ', 'value')).toEqual(['number:42'])
  expect(read('just some text', 'value')).toEqual([])
  expect(read('https://${{HOST}}/jobs?q=1', 'value')).toEqual(['key:https', 'punct:://', 'reference:${{HOST}}', 'punct:?', 'literal:q', 'punct:='])
})

it('reads what a list shows of a request', () => {
  expect(read('X-Key: a, b, X-Team: shop', 'header-list')).toEqual(['key:X-Key', 'punct::', 'punct:, ', 'key:X-Team', 'punct::'])
  // A long body begins where it was cut, within a string or outside one.
  expect(read('…em 1", "id": 2 }', 'value')).toEqual(['string:em 1"', 'punct:,', 'key:"id"', 'punct::', 'number:2', 'punct:}'])
  expect(read('…, "id": 2, "na…', 'value')).toEqual(['punct:,', 'key:"id"', 'punct::', 'number:2', 'punct:,', 'string:"na…'])
  expect(read('…"id": 2', 'value')).toEqual(['key:"id"', 'punct::', 'number:2'])
  expect(read('…and so on, he said', 'value')).toEqual([])
})

it('reads the JSON in what a program printed, and leaves the rest', () => {
  expect(read('[INFO] started\n[2026-01-02 10:00] ok', 'output')).toEqual([])
  expect(read('200 OK\n{\n  "sent": 3\n}', 'output')).toEqual(['punct:{', 'key:"sent"', 'punct::', 'number:3', 'punct:}'])
})

it('reads long text quickly, and leaves what is longer still', () => {
  const start = performance.now()
  for (const lang of LANGS) for (const c of ['a', ' ', '"', '1', '=', '&x', '<', '/*', '${']) tokens(c.repeat(50_000 / c.length), lang)
  expect(performance.now() - start).toBeLessThan(5_000)
  expect(tokens('{"a":1}'.repeat(10_000), 'json')).toHaveLength(1)
})
