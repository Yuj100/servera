import { expect, test } from 'vitest'
import type { Member } from '@/lib/types'
import { inOrder, mayManage, rolesFor, sharedNames } from './people'

const person = (userId: string, role: Member['role'], more: Partial<Member> = {}): Member => ({ userId, name: userId, email: `${userId}@acme.example`, role, joinedAt: '2026-12-01T00:00:00Z', ...more })

test('you lead, then the roles that may do the most, then names; accounts that are off come last', () => {
  const list = [person('Zoe', 'member'), person('Noor', 'viewer'), person('Ada', 'member'), person('Me', 'member'), person('Kim', 'owner'), person('Bea', 'owner', { disabled: true }), person('', 'admin', { email: 'lee@acme.example' })]
  expect(inOrder(list, 'Me').map((m) => m.name || m.email)).toEqual(['Me', 'Kim', 'lee@acme.example', 'Ada', 'Zoe', 'Noor', 'Bea'])
})

test('only a name that two people have needs more to tell them apart', () => {
  expect([...sharedNames([person('1', 'member', { name: 'Sam Lee' }), person('2', 'viewer', { name: 'Sam Lee' }), person('3', 'viewer', { name: '' }), person('4', 'viewer', { name: '' }), person('Ada', 'viewer')])]).toEqual(['Sam Lee'])
})

test('an admin manages everyone but owners, and never makes one', () => {
  expect(mayManage('admin', 'owner')).toBe(false)
  expect(mayManage('admin', 'admin')).toBe(true)
  expect(mayManage('owner', 'owner')).toBe(true)
  expect(mayManage('member', 'viewer')).toBe(false)
  expect(rolesFor('admin').map((r) => r.role)).toEqual(['viewer', 'member', 'admin'])
  expect(rolesFor('owner')).toHaveLength(4)
})
