import type { Stack } from '@/lib/types'
import { findDatabases, findTemplates, inShort, versionOf } from '../find'
import { DatabaseMark, ImageMark, TemplateMark } from '../marks'
import type { Item, View } from '../steps'
import { TemplateCard } from '../TemplateCard'
import { readImage, understand } from '../understand'
import type { World } from '../world'
import { composeItems } from './compose'

/** Licences that ask something of who runs the database for others. */
const TELLING = /^(?:AGPL|SSPL)/

export function databaseView(text: string, w: World): View {
  const named = !!text.trim()
  const items = findDatabases(w.all.databases, text).map((found): Item => {
    const { database, version } = found
    return {
      id: `database:${database.key}:${version ?? ''}`,
      mark: <DatabaseMark database={database} />,
      name: named ? [database.name, versionOf(found)].filter(Boolean).join(' ') : database.name,
      hint: TELLING.test(database.license) ? database.license : undefined,
      end: !named && versionOf(found),
      act: () => w.create.database(database, version),
    }
  })
  return { ask: 'Which database?', ...listed(items, w, text) }
}

export const nothing = (text: string) => ({ text: `Nothing here is called “${text.trim()}”` })

/** The rows of something the server lists; when it could not be read, or none fits, why. */
export function listed(items: Item[], w: World, text: string): Pick<View, 'items' | 'waiting' | 'note'> {
  if (items.length || !w.ready) return { items, waiting: !w.ready }
  if (w.unread) return { items: [{ id: 'again', name: 'Try Again', act: w.readAll }], note: { text: w.unread, bad: true } }
  return { items, note: nothing(text) }
}

/** What the most people look for comes first; a new category stands at the end until it is given a place. */
const CATEGORIES = ['Publishing', 'Automation', 'Analytics', 'Communication', 'Productivity', 'AI', 'Content', 'Developer tools', 'Monitoring', 'Security', 'Business', 'Marketing', 'Design', 'Finance', 'Media']
const rank = (t: Stack) => (CATEGORIES.indexOf(t.category) + 1 || CATEGORIES.length + 1) - 1

export function templateView(text: string, w: World): View {
  const typed = !!text.trim()
  const found = typed ? findTemplates(w.all.templates, text) : [...w.all.templates].sort((a, b) => rank(a) - rank(b) || a.category.localeCompare(b.category) || a.name.localeCompare(b.name, 'en', { sensitivity: 'base' }))
  const items = found.map((t, i): Item => ({
    id: t.key,
    mark: <TemplateMark template={t} />,
    name: t.name,
    about: inShort(t),
    heading: !typed && t.category !== found[i - 1]?.category ? t.category : undefined,
    act: () => w.create.template(t),
  }))
  return {
    ask: 'Which app?',
    ...listed(items, w, text),
    card: (id) => {
      const template = found.find((t) => t.key === id)
      return template && <TemplateCard template={template} />
    },
  }
}

/** Images that run without a setting: for a first try, and to show what is asked for. */
const IMAGES = [
  ['nginx', 'Web server'],
  ['rabbitmq', 'Message queue'],
  ['memcached', 'Cache'],
  ['adminer', 'Database browser'],
]

export function imageView(text: string, w: World): View {
  const ask = 'An image’s name, such as nginx:1.27'
  const run = (image: string) => ({ id: `image:${image}`, mark: <ImageMark image={image} />, name: image, act: () => w.create.image(image) })
  if (!text.trim()) return { ask, items: IMAGES.map(([image, hint]) => ({ ...run(image), hint })) }
  const [meant] = understand(text)
  if (meant?.is === 'compose' && meant.image) return { ask, items: composeItems(meant, w) }
  const image = readImage(text)
  return { ask, items: image ? [{ ...run(image), verb: 'Run' }] : [], note: image ? undefined : { text: 'This is not the name of an image' } }
}
