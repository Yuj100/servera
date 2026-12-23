import { ArrowRight, Clock, Globe, GitBranch, Webhook } from 'lucide-react'
import { LanguageMark } from '@/components/LanguageMark'
import { REQUEST_METHODS } from '@/lib/cron'
import { repoProvider } from '@/lib/github'
import type { FunctionRuntime } from '@/lib/types'
import { findRepos } from '../find'
import { ChoiceMark, Glyph, ImageMark } from '../marks'
import { localTime, presets, readSchedule } from '../schedule'
import type { Item, Step, View } from '../steps'
import { isImage, readImage } from '../understand'
import type { World } from '../world'
import { listed, nothing } from './catalogue'
import { repoItem, repoLinks } from './git'
import { promptItem } from './start'

type At<T extends Step['at']> = Extract<Step, { at: T }>

/** Found by what is written in them as well as by their own names. */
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

/** A whole address, or one whose https:// was left out. */
function readURL(text: string): string | undefined {
  const url = /^https?:\/\//i.test(text.trim()) ? text.trim() : `https://${text.trim()}`
  return /^https?:\/\/[^\s/]+[.:][^\s]+$/i.test(url) && URL.canParse(url) ? url : undefined
}

const requestItem = (url: string, w: World): Item => ({ id: 'request', mark: <Glyph of={Globe} />, verb: 'Call', name: url, act: () => w.go({ at: 'method', url }) })

export function urlView(text: string, w: World): View {
  const url = readURL(text)
  return { ask: 'Which URL?', items: url ? [requestItem(url, w)] : [], note: url || !text.trim() ? undefined : { text: 'Write a whole address: https://api.example.com/jobs' } }
}

export function methodView(text: string, { url }: At<'method'>, w: World): View {
  const items = REQUEST_METHODS.map((method) => ({ id: method, mark: <Glyph of={Globe} />, name: method, act: () => w.go({ at: 'when', job: { is: 'request', url, method } }) }))
  return { ask: 'Which method?', ...listed(items.filter((i) => i.name.includes(text.trim().toUpperCase())), w, text) }
}

export function cronView(text: string, w: World): View {
  const ask = 'What should run? Repository, image or URL'
  const use = { for: 'cron' } as const
  const { data: repos = [], pending } = w.repos
  if (!text.trim()) {
    return {
      ask,
      waiting: pending,
      items: [
        { id: 'function', mark: <ChoiceMark choice="function" />, name: 'A New Function…', act: () => w.go({ at: 'language', schedule: true }) },
        { id: 'url', mark: <Glyph of={Globe} />, name: 'A Request to a URL…', act: () => w.go({ at: 'url' }) },
        ...findRepos(repos, '').map((r) => repoItem(r, use, w)),
        ...(pending || repos.length ? [] : [{ id: 'git', mark: <ChoiceMark choice="git" />, name: 'A Git Repository…', act: () => w.go({ at: 'git', use }) }]),
      ],
    }
  }
  const found = findRepos(repos, text)
  // One word is a repository before it is an image.
  const image = readImage(text)
  // Any address of two words could be a repository's; one on a known host is.
  const links = repoLinks(text, use, w)
  const call = /^https?:\/\//i.test(text.trim()) && readURL(text)
  const known = repoProvider(text.trim()) !== 'git'
  const items = [
    ...(known ? links : []),
    ...(call ? [requestItem(call, w)] : []),
    ...(known ? [] : links),
    ...(image && (isImage(image) || !(found.length || pending)) ? [{ id: `image:${image}`, mark: <ImageMark image={image} />, name: image, act: () => w.go({ at: 'command', image }) }] : []),
    ...found.map((r) => repoItem(r, use, w)),
  ]
  return { ask, items, waiting: pending, note: items.length || pending ? undefined : nothing(text) }
}

/** An image that does one thing has it as its own command; most need to be told. */
export function commandView(text: string, { image }: At<'command'>, w: World): View {
  const command = text.trim()
  return {
    ask: 'Which command?',
    items: [
      {
        id: 'command',
        mark: <ImageMark image={image} />,
        verb: command ? 'Run' : undefined,
        name: command || 'The Image’s Own Command',
        act: () => w.go({ at: 'when', job: { is: 'image', image, command: command || undefined } }),
      },
    ],
  }
}

/** What is said in words is meant by the person's own clock; what is written for cron is UTC, as the server runs it. */
export function whenView(text: string, { job }: At<'when'>, w: World): View {
  const read = readSchedule(text.trim() ? text : w.begun)
  const schedules = [...(read ? [read] : []), ...(text.trim() ? [] : presets().filter((s) => s.cron !== read?.cron))]
  return {
    ask: 'When? For example, weekdays at 8',
    note: schedules.length ? undefined : { text: 'Say it as “every 10 minutes”, “mondays at 9” or in cron’s own five fields' },
    items: schedules.map((s) => {
      const here = s.utc && localTime(s)
      return { id: s.cron, name: s.name, hint: s.utc ? `UTC${here ? `, ${here} here` : ''}` : undefined, act: () => w.create.job(job, s.cron) }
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
