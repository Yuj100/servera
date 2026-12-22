import { File, FilePen, FileUp } from 'lucide-react'
import { pluralize } from '@/lib/format'
import type { ComposePlan } from '@/lib/types'
import { ChoiceMark, Glyph } from '../marks'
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
  return file ? { ask, items: composeItems(file, w) } : { ask, items: [], note: { text: 'This is no Compose file, and no link to one' } }
}

/** What a file makes, and the way to look it over first. */
export function composeItems(file: ComposeFile, w: World): Item[] {
  const { data, error } = w.compose
  if (error) {
    const mark = <ChoiceMark choice="compose" />
    return [{ id: 'compose', mark, problem: error, ...(file.content ? { name: 'Correct the Compose File…', act: () => w.openCompose(file) } : { name: 'Read the File Again', act: w.readCompose }) }]
  }
  const plan = data?.plan
  const count = plan?.services.length
  const missing = plan ? toFill(plan) : 0
  return [
    {
      id: 'compose',
      mark: <ChoiceMark choice="compose" />,
      verb: 'Import',
      name: `${count ? pluralize(count, 'Service') : 'a Compose File'}${missing ? '…' : ''}`,
      hint: plan?.services.map((s) => s.name).join(', '),
      act: () => w.importCompose(file),
    },
    ...(missing ? [] : [{ id: 'look', mark: <Glyph of={File} />, name: 'Look It Over First…', act: () => w.openCompose(file) }]),
  ]
}

/** How many values the file leaves for a person to fill in. */
export const toFill = (plan: ComposePlan) => plan.variables.filter((v) => v.required).length
