import { expect, test } from 'vitest'
import type { ImportPlan } from '@/lib/types'
import { chosen, nothingLeftOut, whatComes } from './whatComes'

test('a plan from Dokploy says where the files stay, and chooses by the IDs there', () => {
  const service = { sourceId: 'app-web', name: 'web', kind: 'app', warnings: [], volumeMount: '/uploads', moreVolumes: ['/cache'] }
  const plan = { source: 'dokploy', projectName: 'Shop', checklist: [], domains: [], environments: [{ sourceId: 'env', name: 'production', services: [service], sharedVariables: [], checklist: [] }] } as unknown as ImportPlan
  const left = nothingLeftOut(undefined)
  expect(whatComes(plan, left).services[0].remarks).toEqual(['The files in /uploads and /cache stay on Dokploy'])
  expect(chosen(plan, { ...left, services: new Set(['app-web']) })).toEqual({ environmentIds: ['env'], withoutServices: ['app-web'], withoutDomains: [] })
})
