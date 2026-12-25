import { describe, expect, it } from 'vitest'
import type { BackPlan, DataLoss } from '@/lib/types'
import { backIn, endedByCopy, lossOfCopy, lossRow, openLosses, planWords, tableName } from './losses'

const NOW = new Date(2026, 11, 22, 14, 5).getTime()
const loss = (over: Partial<DataLoss> = {}): DataLoss => ({
  id: 'l1',
  projectId: 'p',
  environmentId: 'e',
  serviceId: 'db',
  service: 'postgres',
  state: 'open',
  quiet: false,
  title: '14 tables disappeared from postgres',
  detail: 'users, orders, payments and 11 more, about 104,000 rows. A deploy of api was running.',
  tables: [],
  rows: 104_000,
  happenedAt: new Date(2026, 11, 22, 14, 2, 11).toISOString(),
  exact: true,
  noticedAt: '',
  during: [],
  until: '',
  ...over,
})
const copy = (state: 'preparing' | 'ready' | 'failed', detail?: string) => ({ state, detail, serviceId: 'cp', name: 'postgres-1402', startedAt: '', usedBy: [] })
const plain = (s: string) => s.replaceAll(' ', ' ')

describe('a loss on the database’s page', () => {
  it('says what, when and what else ran, and offers the way back', () => {
    const r = lossRow(loss(), NOW)
    expect(plain(r.title)).toBe('14 tables disappeared at 14:02')
    expect(r).toMatchObject({ note: loss().detail, step: 'reopen', busy: false })
    expect(r.tone).toBeUndefined()
    expect(plain(lossRow(loss({ exact: false }), NOW).title)).toBe('14 tables disappeared around 14:02')
    expect(plain(lossRow(loss(), NOW + 86_400_000).title)).toBe('14 tables disappeared yesterday at 14:02')
    expect(plain(lossRow(loss(), NOW, true).title)).toBe('14 tables disappeared from postgres at 14:02')
    expect(plain(lossRow(loss({ title: 'The table users in postgres lost its rows' }), NOW).title)).toBe('The table users lost its rows at 14:02')
  })

  it('speaks of one thing as it', () => {
    const one = loss({ title: 'The table users disappeared from postgres', copy: copy('ready') })
    expect(lossRow(one, NOW)).toMatchObject({ one: true, note: 'It is open again in a copy beside this database.' })
    expect(lossRow(loss(), NOW).one).toBe(false)
  })

  it('says why there is no button', () => {
    expect(lossRow(loss({ problem: 'The log of that time is gone' }), NOW).step).toBeUndefined()
    expect(lossRow(loss({ problem: 'The copy needs about 40 GB on the disk of web-1, which has 3 GB left. Free some space and try again.' }), NOW)).toMatchObject({ note: loss().detail, problem: 'The copy needs about 40 GB on the disk of web-1, which has 3 GB left. Free some space and try again.', busy: false })
  })

  it('follows the copy, then the way back', () => {
    expect(lossRow(loss({ copy: copy('preparing') }), NOW)).toMatchObject({ step: 'reopen', busy: true })
    expect(lossRow(loss({ copy: copy('failed', 'base backup checksum mismatch') }), NOW)).toMatchObject({ note: 'The copy could not be made: base backup checksum mismatch.', tone: 'danger', step: 'reopen' })
    expect(lossRow(loss({ copy: copy('ready') }), NOW)).toMatchObject({ note: 'They are open again in a copy beside this database.', step: 'back', busy: false })
    expect(lossRow(loss({ copy: copy('ready'), bringBack: { state: 'running', startedAt: '' } }), NOW)).toMatchObject({ step: 'back', busy: true })
    expect(lossRow(loss({ copy: copy('ready'), bringBack: { state: 'failed', detail: 'the disk is full', startedAt: '' } }), NOW)).toMatchObject({ note: 'They could not be brought back: the disk is full.', tone: 'danger', step: 'back' })
  })

  it('shows what waits here, and on the copy what its database still misses', () => {
    const all = [loss(), loss({ id: 'l2', quiet: true }), loss({ id: 'l3', state: 'dismissed' }), loss({ id: 'l4', state: 'copied', endedWhy: 'looked', serviceId: 'other', copy: copy('ready') })]
    expect(openLosses(all, 'db').map((l) => l.id)).toEqual(['l1'])
    expect(lossOfCopy(all, 'cp')?.id).toBe('l4')
    const back = [loss({ copy: copy('ready'), endedWhy: 'back' })]
    expect([lossOfCopy(back, 'cp'), endedByCopy(back, 'cp'), endedByCopy(back, 'db'), endedByCopy(all, 'cp')]).toEqual([undefined, back[0], undefined, undefined])
    expect(['14 tables disappeared from postgres', 'The table users in postgres lost its rows', 'The database shop disappeared from postgres'].map((title) => backIn(loss({ title })))).toEqual([
      'The lost tables are back in postgres',
      'The lost table is back in postgres',
      'The lost database is back in postgres',
    ])
    expect(lossOfCopy([loss({ copy: copy('preparing') })], 'cp')).toBeUndefined()
  })
})

describe('what bringing them back would do', () => {
  const t = (name: string, action: 'create' | 'fill' | 'skip', over = {}) => ({ database: 'app', schema: 'public', name, action, bytes: 1, ...over })
  const plan = (tables: BackPlan['tables'], problem?: string): BackPlan => ({ tables, others: [], bytes: 1, problem })
  it('counts what is made and what is filled', () => {
    expect(planWords(plan([t('a', 'create'), t('b', 'create')]), 'postgres')).toBe('2 tables are created again, with everything they held then. It is all or nothing, and nothing else in postgres changes.')
    expect(planWords(plan([t('a', 'create'), t('b', 'fill')]), 'postgres')).toMatch(/^1 table is created again and 1 is filled, with/)
    expect(planWords(plan([t('b', 'fill')]), 'postgres')).toBe('1 empty table is filled, with everything it held then. It is all or nothing, and nothing else in postgres changes. Writes to the table that is filled wait until it is done.')
    expect(planWords({ ...plan([t('a', 'create'), t('b', 'create')]), others: [{ kind: 'foreign key', name: 'audit_user_id_fkey on public.audit' }] }, 'postgres')).toBe(
      '2 tables are created again, with everything they held then. It is all or nothing. Their foreign keys to and from other tables come back too, and writes to those wait until it is done.',
    )
    expect(planWords({ ...plan([t('a', 'create')]), others: [{ kind: 'foreign key', name: 'a_b_fkey on public.a' }] }, 'postgres')).toContain('Its foreign keys')
    // MySQL has no schemas, and cannot make tables and fill others in one go.
    const my = { schema: '' }
    expect(planWords(plan([t('a', 'create', my), t('b', 'fill', my)]), 'mysql')).toContain('Those that are gone come back first, all or none, and the empty ones are filled right after, and nothing else in mysql changes.')
    expect(planWords(plan([t('a', 'create', my)]), 'mysql')).toContain('It is all or nothing')
    expect(tableName(t('a', 'create', my), plan([t('a', 'create', my)]))).toBe('a')
    expect(planWords(plan([t('b', 'skip')], 'there is nothing to bring back'), 'postgres')).toBe('There is nothing to bring back.')
  })
  it('names a table by what tells it apart', () => {
    const one = plan([t('users', 'skip'), t('entries', 'skip', { schema: 'audit' })])
    expect(one.tables.map((x) => tableName(x, one))).toEqual(['users', 'audit.entries'])
    const two = plan([t('users', 'skip'), t('users', 'skip', { database: 'shop' })])
    expect(two.tables.map((x) => tableName(x, two))).toEqual(['app: users', 'shop: users'])
  })
})
