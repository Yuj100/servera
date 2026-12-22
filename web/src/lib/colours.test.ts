import { readFileSync } from 'node:fs'
import { expect, test } from 'vitest'

// What the tokens are on each ground, read from the style sheet as a browser would: later and closer wins.
const css = readFileSync(new URL('../index.css', import.meta.url), 'utf8').replace(/\/\*[\s\S]*?\*\//g, '')
const tokensOf = (selector: string) => {
  const found: Record<string, string> = {}
  for (const [, on, body] of css.matchAll(/(?:^|\n)((?:[^\n{}@]+,\n)*[^\n{}@]+) \{\n([^{}]*)\}/g)) {
    if (!on.split(',').some((s) => s.trim() === selector)) continue
    for (const [, name, value] of body.matchAll(/--([\w-]+): (#[0-9a-f]{6});/g)) found[name] = value
  }
  return found
}

const page = { dark: tokensOf(':root'), light: { ...tokensOf(':root'), ...tokensOf("[data-theme='light']") } }
// `.over` and `.pane` weigh less than the light theme's own rules for them.
const over = { dark: { ...page.dark, ...tokensOf('.over') }, light: { ...page.light, ...tokensOf('.over'), ...tokensOf("[data-theme='light'] .over") } }

const light = (hex: string) => {
  const [r, g, b] = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4))
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}
const contrast = (a: string, b: string) => {
  const [hi, lo] = [light(a), light(b)].sort((x, y) => y - x)
  return (hi + 0.05) / (lo + 0.05)
}

test.each([
  ['the page, dark', page.dark, ['bg', 'surface', 'surface-2', 'pane']],
  ['the page, light', page.light, ['bg', 'surface', 'surface-2', 'surface-3', 'pane']],
  ['what floats, dark', over.dark, ['surface', 'surface-2', 'surface-3', 'field', 'pane']],
  ['what floats, light', over.light, ['surface', 'surface-2', 'surface-3', 'field', 'pane']],
])('quiet text can be read on %s', (_, tokens, grounds) => {
  for (const text of ['fg', 'fg-muted', 'fg-subtle']) {
    for (const ground of grounds) expect(contrast(tokens[text], tokens[ground]), `${text} on ${ground}`).toBeGreaterThanOrEqual(4.5)
  }
})
