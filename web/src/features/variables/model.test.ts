import { describe, expect, test } from 'vitest'
import type { ReferenceScope, References, Variable, VariableChange } from '@/lib/types'
import { asName, asText, counts, editOf, found, fromText, hushed, inverse, leftOut, news, onTop, patched, problems, refusal, renamed, rowsOf, said, sharedIn, spoken, toCopy, veiled, type VariableList } from './model'

const variable = (key: string, value: string, sealed = false): Variable => ({ id: key, serviceId: null, environmentId: 'e', key, value, sealed, updatedAt: '' })

const list = (variables: Variable[], more: Partial<VariableList> = {}): VariableList => ({
  variables,
  resolved: Object.fromEntries(variables.filter((v) => !v.sealed && !v.value.includes('${{')).map((v) => [v.key, v.value])),
  unreadable: variables.filter((v) => v.sealed).map((v) => v.key),
  provided: [],
  warnings: [],
  changes: {},
  ...more,
})

const change = (key: string, what: VariableChange['change']): VariableChange => ({ key, change: what })

const service = (id: string, name: string, slug: string, own: string[]): ReferenceScope => ({ id, name, slug, kind: 'app', template: '', icon: '', sourceType: '', own, provided: ['SERVERA_PRIVATE_DOMAIN'] })

const refs: References = {
  shared: ['LOG_LEVEL', 'REGION'],
  services: [service('api', 'api', 'api', ['HOST', 'PORT', 'URL']), service('pg', 'Postgres', 'postgres', ['DATABASE_URL', 'POSTGRES_PASSWORD'])],
}

const keys = (l: VariableList) => l.variables.map((v) => v.key)

describe('an edit on its way', () => {
  const held = list([variable('B', '1'), variable('S', '', true)])

  test('shows at once, by name, and waits for a deploy where something runs', () => {
    const now = patched(held, { set: { A: 'x', B: '2' } }, true)
    expect(keys(now)).toEqual(['A', 'B', 'S'])
    expect(now.resolved).toEqual({ A: 'x', B: '2' })
    expect(now.changes).toEqual({ A: change('A', 'added'), B: change('B', 'edited') })
    expect(patched(held, { set: { A: 'x' } }, false).changes).toEqual({})
  })

  test('says nothing yet about where a reference leads', () => {
    expect(patched(held, { set: { B: '${{api.HOST}}' } }, true).resolved).toEqual({})
  })

  test('keeps a sealed value sealed when it is replaced', () => {
    const now = patched(held, { set: { S: 'new' } }, true)
    expect(now.variables.find((v) => v.key === 'S')).toMatchObject({ value: '', sealed: true })
    expect(now.unreadable).toEqual(['S'])
    expect(now.resolved).not.toHaveProperty('S')
  })

  test('seals', () => {
    const now = patched(held, { seal: ['B'] }, true)
    expect(now.variables.find((v) => v.key === 'B')).toMatchObject({ value: '', sealed: true })
    expect(now.unreadable).toEqual(['S', 'B'])
    expect(now.resolved).toEqual({})
  })

  test('deletes: one that never ran is gone, one that runs waits', () => {
    expect(patched(held, { remove: ['B'] }, true).changes).toEqual({ B: change('B', 'removed') })
    expect(patched({ ...held, changes: { B: change('B', 'added') } }, { remove: ['B'] }, true).changes).toEqual({})
  })

  test('one that is back after it was deleted is edited, not new', () => {
    const gone = list([], { changes: { B: change('B', 'removed') } })
    expect(patched(gone, { set: { B: '3' } }, true).changes).toEqual({ B: change('B', 'edited') })
  })

  test('says the same while the answer to it comes in halves', () => {
    const added = editOf(held, { set: { A: 'x' } }, true)
    const waiting = { A: change('A', 'added') }
    const withA = list([variable('A', 'x'), variable('B', '1')])
    for (const half of [withA, { ...held, changes: waiting }, { ...withA, changes: waiting }]) expect(onTop(half, [added], true).changes).toEqual(waiting)

    const removed = editOf(held, { remove: ['B'] }, true)
    expect(onTop(list([variable('S', '', true)]), [removed], true).changes).toEqual({ B: change('B', 'removed') })
  })

  test('says nothing of its own where nothing is deployed', () => {
    const edits = [editOf(held, { set: { A: 'x' }, remove: ['B'] }, false)]
    expect(onTop(held, edits, false).changes).toEqual({})
    expect(keys(onTop(held, edits, false))).toEqual(['A', 'S'])
  })

  test('is put back from what the list held', () => {
    expect(inverse(held, { set: { A: 'x', B: '2' }, remove: [] })).toEqual({ set: { B: '1' }, remove: ['A'] })
    expect(inverse(held, { remove: ['B'] })).toEqual({ set: { B: '1' }, remove: [] })
    expect(inverse(held, { set: { S: 'new' } })).toBeNull()
    expect(inverse(held, { remove: ['S'] })).toBeNull()
  })
})

describe('another name', () => {
  test('takes the value along, and what leads to it in the same list', () => {
    const held = list([variable('HOST', 'h'), variable('URL', 'http://${{HOST}}:${{ api.HOST }}/${{Postgres.HOST}}'), variable('S', '', true)])
    expect(renamed(held, 'HOST', 'NAME', refs, 'api')).toEqual({ set: { NAME: 'h', URL: 'http://${{NAME}}:${{api.NAME}}/${{Postgres.HOST}}' }, remove: ['HOST'] })
  })

  test('of a shared one follows only what is shared', () => {
    const held = list([variable('REGION', 'eu'), variable('X', '${{shared.REGION}}-${{api.REGION}}')])
    expect(renamed(held, 'REGION', 'ZONE', refs)).toEqual({ set: { ZONE: 'eu', X: '${{shared.ZONE}}-${{api.REGION}}' }, remove: ['REGION'] })
  })

  test('of one that leads to itself by name', () => {
    expect(renamed(list([variable('A', '${{A}}')]), 'A', 'B', refs, 'api')).toEqual({ set: { B: '${{B}}' }, remove: ['A'] })
  })
})

describe('what was done, in words', () => {
  const held = list([variable('A', '1'), variable('S', '', true)])

  test('counts what is new, what differs and what goes', () => {
    expect(news(held, { A: '1', B: '2', S: 'x' })).toEqual({ B: '2', S: 'x' })
    expect(counts(held, { set: { A: '2', B: '2' }, remove: ['S'] })).toEqual({ added: 1, updated: 1, deleted: 1 })
  })

  test('says it in one short line', () => {
    expect(said({ added: 5, updated: 0, deleted: 0 })).toBe('5 variables added')
    expect(said({ added: 1, updated: 0, deleted: 0 })).toBe('1 variable added')
    expect(said({ added: 5, updated: 2, deleted: 0 })).toBe('5 added, 2 updated')
    expect(said({ added: 1, updated: 2, deleted: 3 })).toBe('1 added, 2 updated, 3 deleted')
    expect(said({ added: 0, updated: 0, deleted: 0 })).toBe('Nothing changed')
  })

  test('says which lines of a paste were left out', () => {
    const lines = (...n: number[]) => n.map((line) => ({ line, why: 'expected NAME=value' }))
    expect(leftOut([])).toBeUndefined()
    expect(leftOut(lines(3))).toBe('Line 3 was left out: expected NAME=value')
    expect(leftOut(lines(3, 5))).toBe('Lines 3 and 5 were left out')
    expect(leftOut(lines(3, 5, 8, 9))).toBe('Lines 3, 5, 8 and 9 were left out')
    expect(leftOut(lines(1, 2, 3, 4, 5))).toBe('5 lines were left out')
  })
})

describe('the rows', () => {
  const held = list([variable('API_KEY', 'secret'), variable('DB', '${{Postgres.DATABASE_URL}}'), variable('S', '', true)], {
    changes: { OLD: change('OLD', 'removed'), API_KEY: change('API_KEY', 'edited') },
  })

  test('hold the deleted ones among the others where they can be put back', () => {
    expect(rowsOf(held, true).map((r) => [r.key, !!r.gone])).toEqual([
      ['API_KEY', false],
      ['DB', false],
      ['OLD', true],
      ['S', false],
    ])
    expect(rowsOf(held, false).map((r) => r.key)).toEqual(['API_KEY', 'DB', 'S'])
  })

  test('are found by name and by where they lead, never by a value nobody sees', () => {
    const look = (text: string) => rowsOf(held, true).filter((r) => found(r, text)).map((r) => r.key)
    expect(look('api key')).toEqual(['API_KEY'])
    expect(look('postgres')).toEqual(['DB'])
    expect(look('old')).toEqual(['OLD'])
    expect(look('secret')).toEqual([])
  })
})

describe('as text', () => {
  const held = list([variable('KEY', 'a\nb'), variable('S', '', true), variable('A', '1')])

  test('is a .env file by name, a sealed one its name in a comment', () => {
    expect(asText(held)).toBe('A=1\nKEY="a\\nb"\n# S is sealed')
  })

  test('changes nothing when it is saved as it came', () => {
    expect(fromText(held, asText(held))).toEqual({ patch: { set: {} }, errors: [] })
  })

  test('a line that is gone deletes its variable, but not a sealed one', () => {
    expect(fromText(held, 'A=2\nNEW=3')).toEqual({ patch: { set: { A: '2', NEW: '3' }, remove: ['KEY'] }, errors: [] })
  })

  test('replaces a sealed one that gets a value', () => {
    expect(fromText(held, `${asText(held)}\nS=new`).patch).toEqual({ set: { S: 'new' } })
  })

  test('says what it cannot read', () => {
    expect(fromText(held, 'A=1\nwhat').errors).toHaveLength(1)
  })

  test('is copied as the app gets it, without what nobody can read', () => {
    const l = list([variable('DB', '${{Postgres.DATABASE_URL}}'), variable('S', '', true), variable('T', '${{S}}'), variable('U', '${{gone.X}}')], {
      resolved: { DB: 'postgres://x', U: '' },
      unreadable: ['S', 'T'],
    })
    expect(toCopy(l)).toEqual({ text: 'DB=postgres://x\nU=', count: 2, left: 2 })
    // Of shared variables nobody knows where they lead: the reference itself is copied.
    expect(toCopy(list([variable('X', '${{api.HOST}}')])).text).toContain('${{api.HOST}}')
  })
})

describe('what is wrong', () => {
  const of = (variables: Variable[], warnings: string[] | undefined, selfId: string | undefined = 'api') => problems(list(variables, { warnings }), refs, selfId)

  test('a service that is not there, with the one that is meant', () => {
    const { rows, rest } = of([variable('URL', 'x${{Postgress.DATABASE_URL}}y')], ['reference to unknown service "Postgress"'])
    expect(rows.URL).toEqual({
      text: 'No service is called Postgress',
      at: [1, 28],
      fix: { path: 'Postgres.DATABASE_URL', value: 'x${{Postgres.DATABASE_URL}}y' },
    })
    expect(rest).toEqual([])
  })

  test('a service that was deleted, and never another one in its place', () => {
    const gone = { id: 'gone', name: 'PostgreSQL' }
    const said = ['reference to unknown service "PostgreSQL"']
    const { rows } = problems(list([variable('URL', '${{PostgreSQL.DATABASE_URL}}')], { warnings: said }), refs, 'api', [gone])
    expect(rows.URL).toEqual({ text: 'PostgreSQL was deleted', gone, at: [0, 28] })
    expect(problems(list([], { warnings: said }), refs, 'api', [gone]).rest).toEqual(['PostgreSQL was deleted'])
  })

  test('a variable that is not there: of a service, its own, a shared one', () => {
    const { rows } = of(
      [variable('A', '${{Postgres.STRIPE_KEY}}'), variable('B', '${{NOPE}}'), variable('C', '${{shared.REGON}}')],
      ['reference to unknown variable Postgres.STRIPE_KEY', 'reference to unknown variable api.NOPE', 'reference to unknown variable shared.REGON'],
    )
    expect(rows.A).toEqual({ text: 'Postgres has no variable called STRIPE_KEY', at: [0, 24] })
    expect(rows.B.text).toBe('No variable is called NOPE')
    expect(rows.C).toMatchObject({ text: 'No shared variable is called REGON', fix: { path: 'shared.REGION' } })
  })

  test('is said once the server says it, and at once where the server does not', () => {
    expect(of([variable('A', '${{nope.X}}')], []).rows).toEqual({})
    expect(of([variable('A', '${{nope.X}}')], undefined, undefined).rows.A.text).toBe('No service is called nope')
  })

  test('one that leads back to itself', () => {
    const { rows, rest } = of([variable('HOST', '${{URL}}'), variable('URL', '${{HOST}}/${{PORT}}')], ['circular variable reference: api.HOST'])
    expect(rows).toEqual({ HOST: { text: 'It leads back to itself', at: [0, 8] } })
    expect(rest).toEqual([])
  })

  test('what is broken further on belongs to none of the rows', () => {
    const said = ['variable references nested too deeply', 'reference to unknown service "gone"', 'something new']
    const { rows, rest } = of([variable('A', '${{Postgres.DATABASE_URL}}')], said)
    expect(rows).toEqual({})
    expect(rest).toEqual(['A value leads to a service called gone, which does not exist', 'something new', 'A value leads on through more than ten references'])
    // The server has them in another order each time; the lines stay where they are.
    expect(of([variable('A', '${{Postgres.DATABASE_URL}}')], [...said].reverse()).rest).toEqual(rest)
  })
})

describe('a value in the open', () => {
  test('hides what lets someone in', () => {
    expect(hushed('postgresql://app:p%40ss@db.internal:5432/app')).toBe('postgresql://app:•••@db.internal:5432/app')
    expect(hushed('redis://:p@ss@db.internal')).toBe('redis://:•••@db.internal')
    expect(hushed('https://example.com/a')).toBe('https://example.com/a')
    expect(hushed('sk_live_123456')).toBe('sk_l•••')
    expect(hushed('short')).toBe('•••')
  })

  test('beside a reference keeps what gives nothing away', () => {
    expect(veiled('https://')).toBe('https://')
    expect(veiled('jdbc:postgresql://')).toBe('jdbc:postgresql://')
    expect(veiled('postgres://app:secret@')).toBe('postgres://••••')
    expect(veiled(':')).toBe(':')
    expect(veiled(', ')).toBe(', ')
    expect(veiled(':5432/app')).toBe('••••')
    expect(veiled('şifre')).toBe('••••')
  })

  test('is said aloud without its secret', () => {
    expect(spoken(variable('A', 'x'), false)).toBe('hidden')
    expect(spoken(variable('A', 'x'), true)).toBe('x')
    expect(spoken(variable('A', ''), false)).toBe('empty')
    expect(spoken(variable('A', '', true), true)).toBe('sealed')
    expect(spoken(variable('A', 'http://${{api.HOST}}/v1'), false)).toBe('http:// api.HOST hidden')
    expect(spoken(variable('A', 'pre${{api.HOST}}'), true)).toBe('pre api.HOST')
  })
})

describe('a name and a value the server would refuse', () => {
  test('a name', () => {
    expect(asName('my new-key')).toBe('my_new_key')
    expect(refusal('', '')).toBe('It needs a name')
    expect(refusal('1A', '')).toBe('A name starts with a letter')
    expect(refusal('A.B', '')).toBe('A name has only letters, digits and _')
    expect(refusal('A'.repeat(257), '')).toMatch(/256/)
    expect(refusal('_a1', '')).toBeNull()
  })

  test('a value is measured in bytes', () => {
    expect(refusal('A', 'x'.repeat(65536))).toBeNull()
    expect(refusal('A', 'x'.repeat(65537))).toMatch(/64 KB/)
    expect(refusal('A', 'ş'.repeat(40000))).toMatch(/64 KB/)
  })
})

test('what a service receives from its project', () => {
  const variables = [variable('LOG_LEVEL', 'debug')]
  const resolved = { LOG_LEVEL: 'debug', REGION: 'eu', API_URL: 'https://api', PORT: '8080' }
  // One of its own wins over a shared one of the same name, and a sealed one is named without its value.
  expect(sharedIn({ variables, resolved, sealed: ['STRIPE_KEY'], provided: ['PORT'] })).toEqual(['API_URL', 'REGION', 'STRIPE_KEY'])
  // What an extension added is not the project's.
  const extensions = [{ id: 'x1', name: 'Tripwire', variables: ['STRIPE_KEY'] }]
  expect(sharedIn({ variables, resolved, sealed: ['STRIPE_KEY'], provided: ['PORT'], extensions })).toEqual(['API_URL', 'REGION'])
})
