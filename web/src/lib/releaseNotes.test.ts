import { expect, test } from 'vitest'
import { newsOf } from './releaseNotes'
import type { Release } from './types'

const rel = (version: string, notes: string): Release => ({ version, url: `https://github.com/acme/servera/releases/tag/${version}`, publishedAt: '2026-12-16T00:00:00Z', notes, prerelease: false })

const notes = `A release about functions.

### Added

- **Functions.** A service can be a few files of code.
  They run without a build. ([guide](docs/guides/functions.md))
- \`install.sh --node-name\` names the server.

### Fixed

- **Trying a failed move again** no longer stops the database. It says why the first one failed.

### Upgrade notes

- The edge goes to 2.11.9-3: upgrading restarts it on each server once.
- Nothing to do for apps behind a tunnel.
`

test('reads each entry as a few words and the rest', () => {
  expect(newsOf([rel('v0.2.0', notes)])).toEqual({
    before: ['The edge goes to 2.11.9-3: upgrading restarts it on each server once.'],
    items: [
      {
        title: 'Functions',
        text: 'A service can be a few files of code. They run without a build. ([guide](https://github.com/acme/servera/blob/v0.2.0/docs/guides/functions.md))',
        security: false,
      },
      { title: 'install.sh --node-name names the server', text: '', security: false },
      { title: 'Trying a failed move again no longer stops the database', text: 'It says why the first one failed.', security: false },
    ],
    text: '',
  })
})

test('puts several releases in one list: security first, fixes last, the newest release before the older', () => {
  const news = newsOf([rel('v0.1.2', '### Fixed\n\n- One.\n\n### Added\n\n- Two.\n'), rel('v0.1.1', '### Security\n\n- **Three.** Why.\n\n### Added\n\n- Four.\n')])
  expect(news.items.map((i) => i.title)).toEqual(['Three', 'Two', 'Four', 'One'])
  expect(news.items.map((i) => i.security)).toEqual([true, false, false, false])
})

test('keeps notes that are no list, and lists without a heading', () => {
  expect(newsOf([rel('v0.1.1', 'Small fixes.\n\nThank you.')])).toEqual({ before: [], items: [], text: 'Small fixes.\n\nThank you.' })
  expect(newsOf([rel('v0.1.1', 'Small fixes.\n\n- A log keeps its place.\n* Ubuntu 26.04 works. So does Debian 13.')]).items).toEqual([
    { title: 'A log keeps its place', text: '', security: false },
    { title: 'Ubuntu 26.04 works', text: 'So does Debian 13.', security: false },
  ])
  expect(newsOf([rel('v0.1.1', '')])).toEqual({ before: [], items: [], text: '' })
})

test('a title is never a paragraph', () => {
  const [a, b, c] = newsOf([
    rel(
      'v0.1.1',
      [
        '- **One answer to "is everything fine?"** Servera keeps one list.',
        '- The installer says when a free name is given to a machine behind a router, where it opens from outside only with TCP 80 and 443 forwarded.',
        '- Upgrades: when a release moves the database to a newer PostgreSQL, `upgrade.sh` moves the data with a dump and a restore, and counts it.',
      ].join('\n'),
    ),
  ]).items
  expect([a.title, a.text]).toEqual(['One answer to "is everything fine?"', 'Servera keeps one list.'])
  expect(b.title).toBe('The installer says when a free name is given to a machine behind a router')
  expect(b.text).toMatch(/^The installer .* forwarded\.$/)
  expect(c.title).toBe('Upgrades: when a release moves the database to a newer PostgreSQL')
})
