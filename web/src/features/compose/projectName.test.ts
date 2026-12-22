import { expect, it } from 'vitest'
import type { ComposePlan, ComposeService } from '@/lib/types'
import { projectName } from './projectName'

const service = (name: string, database?: string): ComposeService => ({ name, slug: name, image: name, managed: !!database, database, public: '', variables: {} })
const plan = (...services: ReturnType<typeof service>[]): ComposePlan => ({ services, variables: [] })

it('takes the name the file gives itself', () => {
  const p = plan(service('web'))
  expect(projectName('name: my-shop\nservices:\n', undefined, p)).toBe('my-shop')
  expect(projectName('services:\n  web:\n    name: x\nname: "My Shop" # ours\n', undefined, p)).toBe('My Shop')
  expect(projectName('name: ${NAME}\nservices:\n', undefined, p)).toBe('web')
})

it.each([
  ['https://github.com/docker/awesome-compose/blob/master/wordpress-mysql/compose.yaml', 'wordpress-mysql'],
  ['https://raw.githubusercontent.com/umami-software/umami/master/docker-compose.yml', 'umami'],
  ['https://github.com/supabase/supabase/blob/master/docker/docker-compose.yml', 'supabase'],
  ['https://example.com/compose.yaml', 'web'],
])('takes the folder it came from: %s', (link, name) => {
  expect(projectName('services:', link, plan(service('web')))).toBe(name)
})

it('else the first app, not its database', () => {
  expect(projectName('services:', undefined, plan(service('db', 'postgres'), service('ghost')))).toBe('ghost')
  expect(projectName('services:', undefined, plan(service('db', 'postgres')))).toBe('db')
  expect(projectName('services:', undefined, plan({ ...service('app'), image: 'docker.io/library/ghost:5' }))).toBe('ghost')
})

it('takes the app the file names first, or the one visitors reach', () => {
  const file = 'services:\n  shop:\n    image: acme/shop\n  mail:\n    image: axllent/mailpit\n'
  expect(projectName(file, undefined, plan(service('mail'), service('shop')))).toBe('shop')
  expect(projectName(file, undefined, plan({ ...service('mail'), public: 'domain' }, service('shop')))).toBe('mail')
})
