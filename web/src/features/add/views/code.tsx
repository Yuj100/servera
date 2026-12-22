import { ArrowRight, Clock, Globe, GitBranch, Webhook } from 'lucide-react'
import { LanguageMark } from '@/components/LanguageMark'
import type { FunctionRuntime } from '@/lib/types'
import { findRepos } from '../find'
import { ChoiceMark, Glyph, ImageMark } from '../marks'
import { localTime, PRESETS, readSchedule } from '../schedule'
import type { Item, Step, View } from '../steps'
import { isImage, readImage } from '../understand'
import type { World } from '../world'
import { listed, nothing } from './catalogue'
import { repoItem, repoLinks } from './git'
import { promptItem } from './start'

type At<T extends Step['at']> = Extract<Step, { at: T }>

/** What is written in a language's own name says enough; these run TypeScript under another. */
const TYPESCRIPT = ['bun', 'node', 'deno']

export function languageView(text: string, { schedule }: At<'language'>, w: World): View {
  const typed = text.trim().toLowerCase()
  const fits = (r: FunctionRuntime) => `${r.name} ${TYPESCRIPT.includes(r.key) ? 'typescript javascript' : ''}`.toLowerCase().includes(typed)
  return {
    ask: 'Which language?',
    ...listed(
      w.all.runtimes.filter(fits).map((runtime) => ({
        id: runtime.key,
        mark: <LanguageMark runtime={runtime.key} />,
        name: runtime.name,
        hint: TYPESCRIPT.includes(runtime.key) ? 'TypeScript' : undefined,
        end: runtime.version.replace(/-\d+$/, ''),
        act: () => w.go(schedule ? { at: 'when', job: { is: 'function', runtime } } : { at: 'starter', runtime }),
      })),
      w,
      text,
    ),
  }
}

export function starterView(text: string, { runtime }: At<'starter'>, w: World): View {
  const items: Item[] = [
    { id: 'http', mark: <Glyph of={Globe} />, name: 'HTTP API', act: () => w.create.function(runtime, 'http') },
    { id: 'webhook', mark: <Glyph of={Webhook} />, name: 'Webhook Receiver', act: () => w.create.function(runtime, 'webhook') },
    { id: 'cron', mark: <Glyph of={Clock} />, name: 'Cron Job…', act: () => w.go({ at: 'when', job: { is: 'function', runtime } }) },
    { id: 'repo', mark: <Glyph of={GitBranch} />, name: 'From a Repository…', act: () => w.go({ at: 'git', use: { for: 'function', runtime } }) },
  ]
  const found = items.filter((i) => i.name.toLowerCase().includes(text.trim().toLowerCase()))
  // Anything else it should do is work for an agent.
  return { ask: 'What should it do?', items: found.length ? found : [promptItem(`a ${runtime.name} function: ${text.trim()}`, w)] }
}

export function cronView(text: string, w: World): View {
  const ask = 'What should run?'
  const use = { for: 'cron' } as const
  const { data: repos = [], pending } = w.repos
  if (!text.trim()) {
    return {
      ask,
      waiting: pending,
      items: [
        { id: 'function', mark: <ChoiceMark choice="function" />, name: 'A New Function…', act: () => w.go({ at: 'language', schedule: true }) },
        ...findRepos(repos, '').map((r) => repoItem(r, use, w)),
        ...(pending || repos.length ? [] : [{ id: 'git', mark: <ChoiceMark choice="git" />, name: 'A Git Repository…', act: () => w.go({ at: 'git', use }) }]),
      ],
    }
  }
  const found = findRepos(repos, text)
  // One word is a repository before it is an image.
  const image = readImage(text)
  const items = [
    ...repoLinks(text, use, w),
    ...(image && (isImage(image) || !(found.length || pending)) ? [{ id: `image:${image}`, mark: <ImageMark image={image} />, name: image, act: () => w.go({ at: 'when', job: { is: 'image', image } }) }] : []),
    ...found.map((r) => repoItem(r, use, w)),
  ]
  return { ask, items, waiting: pending, note: items.length || pending ? undefined : nothing(text) }
}

/** Schedules are UTC, as the server runs them; the hour on the person's own clock stands beside. */
export function whenView(text: string, { job }: At<'when'>, w: World): View {
  const read = readSchedule(text.trim() ? text : w.begun)
  const schedules = [...(read ? [read] : []), ...(text.trim() ? [] : PRESETS.filter((s) => s.cron !== read?.cron))]
  return {
    ask: 'When? For example, weekdays at 8',
    note: schedules.length ? undefined : { text: 'Say it as “every 10 minutes”, “mondays at 9” or in cron’s own five fields' },
    items: schedules.map((s) => {
      const here = localTime(s)
      return { id: s.cron, name: s.name, hint: /\d\d:\d\d/.test(s.name) ? `UTC${here ? `, ${here} here` : ''}` : undefined, end: s.name === s.cron ? undefined : <code className="font-mono">{s.cron}</code>, act: () => w.create.job(job, s.cron) }
    }),
  }
}

export function promptView(text: string, w: World, copy: Item): View {
  return {
    ask: 'What should your agent build?',
    agent: true,
    items: [
      text.trim() || w.copied ? copy : { ...copy, name: 'Copy a Prompt for Existing Code' },
      { id: 'agents', mark: <Glyph of={ArrowRight} />, name: 'Set Up an Agent', act: w.openAgents },
    ],
  }
}
