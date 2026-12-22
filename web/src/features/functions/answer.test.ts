import { describe, expect, it } from 'vitest'
import { placesIn, pretty } from './answer'

describe('pretty', () => {
  it('indents JSON and leaves the rest', () => {
    expect(pretty(' {"a":[1]} ')).toBe('{\n  "a": [\n    1\n  ]\n}')
    expect(pretty('{not json}')).toBe('{not json}')
    expect(pretty('<p>hi</p>')).toBe('<p>hi</p>')
  })
})

describe('placesIn', () => {
  const files = ['index.ts', 'lib/db.ts', 'main.py', 'index.php']
  it('finds a place in every runtime', () => {
    expect(placesIn('    at Object.fetch (/fn/app/lib/db.ts:7:41)', files)).toEqual(['    at Object.fetch (/fn/app/', { text: 'lib/db.ts:7:41', path: 'lib/db.ts', line: 7, column: 41 }, ')'])
    expect(placesIn('  File "/fn/app/main.py", line 12, in handler', files)[1]).toMatchObject({ path: 'main.py', line: 12, column: 1 })
    expect(placesIn('PHP Fatal error: boom in /fn/app/index.php:3', files)[1]).toMatchObject({ path: 'index.php', line: 3 })
    expect(placesIn('Warning: boom in /fn/app/index.php on line 9', files)[1]).toMatchObject({ path: 'index.php', line: 9 })
  })
  it('leaves what is not one of its files', () => {
    const line = 'at x (/fn/app/node_modules/hono/index.ts:7:41) and /opt/servera/adapter.mjs:27:34'
    expect(placesIn(line, files)).toEqual([line])
  })
})
