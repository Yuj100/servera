import { expect, test } from 'vitest'
import { addRows, allEdits, countEdits, dropNew, keepTheirs, metBy, NONE, overwrite, putBack, remove, setCell, setNew, setRemoved, toChanges, without, withTable } from './edits'

const seven = { id: '7' }

test('holds what changed in a row, and forgets it when it is as it was', () => {
  const one = setCell(NONE, seven, 'status', 'paid', 'open')
  expect(toChanges(one)).toEqual([{ op: 'update', key: seven, values: { status: 'paid' }, was: { status: 'open' } }])
  const two = setCell(one, seven, 'note', null, 'late')
  expect(countEdits(two)).toBe(1)
  // The grid already shows the changed value, so what it was is known from the first change.
  const three = setCell(two, seven, 'status', 'open', 'paid')
  expect(toChanges(three)).toEqual([{ op: 'update', key: seven, values: { note: null }, was: { note: 'late' } }])
  expect(setCell(three, seven, 'note', 'late', null)).toEqual(NONE)
  expect(one.rows['["7"]'].values).toEqual({ status: 'paid' })
})

test('takes one change back and keeps the others', () => {
  const two = setCell(setCell(NONE, seven, 'status', 'paid', 'open'), seven, 'note', null, 'late')
  expect(toChanges(putBack(two, seven, 'note'))).toEqual([{ op: 'update', key: seven, values: { status: 'paid' }, was: { status: 'open' } }])
  expect(putBack(putBack(two, seven, 'note'), seven, 'status')).toEqual(NONE)
  expect(putBack(NONE, seven, 'status')).toBe(NONE)
})

test('removes a row and keeps it again with its changes', () => {
  const edited = setCell(NONE, seven, 'status', 'paid', 'open')
  const removed = setRemoved(edited, seven, true)
  expect(toChanges(removed)).toEqual([{ op: 'delete', key: seven }])
  expect(toChanges(setRemoved(removed, seven, false))).toEqual(toChanges(edited))
  expect(setRemoved(setRemoved(NONE, seven, true), seven, false)).toEqual(NONE)
})

test('adds rows with only what was typed', () => {
  let t = addRows(NONE, {})
  t = addRows(t, { status: 'open' })
  t = setNew(t, 2, 'total', '12')
  t = setNew(t, 2, 'status', undefined)
  expect(t.added.map((r) => r.id)).toEqual([2, 1])
  // In the order they were made.
  expect(toChanges(t)).toEqual([{ op: 'insert', values: {} }, { op: 'insert', values: { total: '12' } }])
  expect(dropNew(dropNew(t, 1), 2)).toEqual(NONE)
})

test('adds pasted rows on top, and applies them in their order', () => {
  const t = addRows(addRows(NONE, { n: 'first' }), { n: 'a' }, { n: 'b' })
  expect(t.added.map((r) => r.values.n)).toEqual(['a', 'b', 'first'])
  expect(toChanges(t).map((c) => c.values?.n)).toEqual(['first', 'a', 'b'])
})

test('frees a unique value before another row takes it', () => {
  let t = addRows(NONE, { email: 'a@example.com' })
  t = setCell(t, { id: '2' }, 'email', 'b@example.com', 'c@example.com')
  t = setRemoved(t, { id: '1' }, true)
  expect(toChanges(t).map((c) => c.op)).toEqual(['delete', 'update', 'insert'])
})

test('tells a key of two columns from another', () => {
  const t = setRemoved(setRemoved(NONE, { order: '1', item: '23' }, true), { order: '12', item: '3' }, true)
  expect(countEdits(t)).toBe(2)
})

test('counts over all tables and drops the ones without a change', () => {
  const e = withTable(withTable({}, 'public.orders', setRemoved(NONE, seven, true)), 'public.users', addRows(addRows(NONE, {}), {}))
  expect(allEdits(e)).toBe(3)
  expect(Object.keys(withTable(e, 'public.orders', NONE))).toEqual(['public.users'])
})

test('takes several rows out, and keeps them after all', () => {
  const eight = { id: '8' }
  const t = addRows(setCell(NONE, seven, 'status', 'paid', 'open'), {}, {})
  const out = remove(t, [2], [seven, eight])
  expect(toChanges(out)).toEqual([{ op: 'delete', key: seven }, { op: 'delete', key: eight }, { op: 'insert', values: {} }])
  // One of them is out already: the rest goes too, and only then all come back.
  expect(countEdits(remove(setRemoved(NONE, seven, true), [], [seven, eight]))).toBe(2)
  expect(toChanges(remove(out, [], [seven, eight]))).toEqual([{ op: 'update', key: seven, values: { status: 'paid' }, was: { status: 'open' } }, { op: 'insert', values: {} }])
})

test('keeps what was changed while the rest was being written', () => {
  const done = addRows(setRemoved(setCell(setCell(NONE, seven, 'status', 'paid', 'open'), seven, 'note', 'x', null), { id: '8' }, true), { status: 'new' })
  expect(without(done, done)).toEqual(NONE)
  const later = setCell(setCell(addRows(done, { status: 'newer' }), seven, 'status', 'sent', 'paid'), { id: '9' }, 'note', 'y', null)
  const left = without(later, done)
  expect(toChanges(left)).toEqual([
    { op: 'update', key: seven, values: { status: 'sent' }, was: { status: 'paid' } },
    { op: 'update', key: { id: '9' }, values: { note: 'y' }, was: { note: null } },
    { op: 'insert', values: { status: 'newer' } },
  ])
  // What is in the database now is what it was changed from.
  expect(setCell(left, seven, 'status', 'paid', 'sent').rows['["7"]']).toBeUndefined()
})

test('keeps or changes what somebody else wrote meanwhile', () => {
  const eight = { id: '8' }
  let t = setCell(setCell(NONE, seven, 'paid', 'true', 'false'), seven, 'note', 'mine', 'read')
  t = setCell(t, eight, 'note', 'x', 'y')
  const met = metBy(t, [{ change: 0, values: { note: 'theirs' } }, { change: 1, gone: true }])
  expect(met).toEqual([
    { key: seven, gone: false, values: [{ column: 'note', theirs: 'theirs', mine: 'mine' }] },
    { key: eight, gone: true, values: [] },
  ])
  expect(toChanges(keepTheirs(t, met))).toEqual([{ op: 'update', key: seven, values: { paid: 'true' }, was: { paid: 'false' } }])
  expect(toChanges(overwrite(t, met))).toEqual([{ op: 'update', key: seven, values: { paid: 'true', note: 'mine' }, was: { paid: 'false', note: 'theirs' } }])
  // Somebody wrote the same: nothing is left to do.
  expect(overwrite(setCell(NONE, seven, 'paid', 'true', 'false'), metBy(setCell(NONE, seven, 'paid', 'true', 'false'), [{ change: 0, values: { paid: 't' } }]))).toEqual(NONE)
})

test('does not send what a value was when only a part of it was read', () => {
  expect(toChanges(setCell(NONE, seven, 'body', 'short', undefined))).toEqual([{ op: 'update', key: seven, values: { body: 'short' }, was: {} }])
})
