import { File, FilePen, FileUp } from 'lucide-react'
import { unanswered } from '@/features/compose/values'
import { pluralize } from '@/lib/format'
import type { ComposePlan } from '@/lib/types'
import { ChoiceMark, Glyph, ImageMark } from '../marks'
import { understand } from '../understand'
import type { Item, View } from '../steps'
import type { ComposeFile, World } from '../world'

export function composeView(text: string, w: World): View {
  const ask = 'Paste the file, or its link'
  if (!text.trim()) {
    return {
      ask,
      items: [
        { id: 'choose', mark: <Glyph of={FileUp} />, name: 'Choose a File…', act: w.chooseFile },
        { id: 'write', mark: <Glyph of={FilePen} />, name: 'Write One…', act: () => w.openCompose() },
      ],
    }
  }
  const file = understand(text).find((m) => m.is === 'compose')
  return file ? { ask, items: composeItems(file, w) } : { ask, items: [], note: { text: 'This is neither a Compose file nor a link to one' } }
}

/** What a file makes, or the command that runs an image, and the way to look it over first. */
export function composeItems(file: ComposeFile & { image?: string }, w: World): Item[] {
  const { data, error } = w.compose
  const mark = file.image ? <ImageMark image={file.image} /> : <ChoiceMark choice="compose" />
  if (error) {
    return [{ id: 'compose', mark, problem: error, ...(file.content ? { name: 'Correct the Compose File…', act: () => w.openCompose(file) } : { name: 'Read the File Again', act: w.readCompose }) }]
  }
  const plan = data?.plan
  const count = plan?.services.length
  const more = plan && needsALook(plan) ? '…' : ''
  const what = file.image
    ? { verb: 'Run', name: file.image + more }
    : { verb: 'Import', name: (count ? pluralize(count, 'Service') : 'a Compose File') + more, about: plan?.services.map((s) => s.name).join(', ') }
  return [
    { id: 'compose', mark, ...what, act: () => w.importCompose(file) },
    ...(more ? [] : [{ id: 'look', mark: <Glyph of={File} />, name: 'Look It Over First…', act: () => w.openCompose(file) }]),
  ]
}

/** What a file may ask for and Servera answers in its own way, as a database's PGDATA; a host's folder becomes a volume, unless it brings settings. */
const ANSWERED = /^(?:[A-Z_]+ |container_name|label_file|healthcheck|routing labels|extra_hosts and dns|platform|sysctls and ulimits|network_mode: (?!host)|host directory (?!.* \/(?:etc|usr|docker-entrypoint)))/

/** Whether a person should see the plan first: a value only they know is missing, or something would not come along. */
export const needsALook = ({ variables, services, notes }: ComposePlan) =>
  unanswered(variables, {}).length > 0 ||
  services.some((s) => s.notCarried?.some((n) => !ANSWERED.test(`${n.what} ${n.why}`))) ||
  // Of the file as a whole, only its networks have their answer here.
  !!notes?.some((n) => !n.startsWith('Networks: '))
