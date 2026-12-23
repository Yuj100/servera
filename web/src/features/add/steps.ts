import type { ReactNode } from 'react'
import type { RequestMethod } from '@/lib/cron'
import type { FunctionRuntime } from '@/lib/types'
import type { FoundRepo } from './find'

/** Code in a repository: a branch and a folder only when they are not its usual ones. */
export interface Code {
  repo: string
  branch?: string
  rootDir?: string
}

/** What a repository is picked for. */
export type Use = { for: 'app' } | { for: 'cron' } | { for: 'function'; runtime: FunctionRuntime }

/** What a schedule is asked for. */
export type Job = { is: 'repo'; code: Code } | { is: 'image'; image: string; command?: string } | { is: 'function'; runtime: FunctionRuntime } | { is: 'request'; url: string; method: RequestMethod }

export type GitServer = 'gitlab' | 'gitea'

/** One question, and what was answered before it. */
export type Step =
  | { at: 'start' }
  | { at: 'git'; use: Use }
  | { at: 'apps'; repo: FoundRepo; apps: string[]; use: Use }
  | { at: 'folder'; repo: FoundRepo; folders: string[]; runtime: FunctionRuntime }
  | { at: 'unread'; repo: FoundRepo; use: Use }
  | { at: 'connect' }
  | { at: 'organization' }
  | { at: 'server'; kind: GitServer }
  | { at: 'token'; kind: GitServer; address: string }
  | { at: 'database' }
  | { at: 'template' }
  | { at: 'image' }
  | { at: 'language'; schedule?: true }
  | { at: 'starter'; runtime: FunctionRuntime }
  | { at: 'cron' }
  | { at: 'command'; image: string }
  | { at: 'url' }
  | { at: 'when'; job: Job }
  | { at: 'compose' }
  | { at: 'prompt' }

/** A row: what it is, and what pressing it does. */
export interface Item {
  id: string
  mark?: ReactNode
  /** What Enter does, said before the name: "Deploy", "Create". */
  verb?: string
  name: string
  /** Before the name and quieter: whose repository it is. */
  of?: string
  /** A word or two after the name, quieter: what tells it from another. */
  hint?: string
  /** What it is, in a few words: after the name, or under it on a phone. A card beside the list says it instead. */
  about?: string
  /** At the row's end. */
  end?: ReactNode
  /** What is wrong with it, on a line of its own. */
  problem?: string
  /** Said above the row, when a new kind begins. */
  heading?: string
  /** A page to open in a tab of its own, instead of something to do here. */
  href?: string
  /** What goes on elsewhere for a while; a failure is said in the row. */
  act?: () => unknown
  /** Reads ahead what pressing it will need. */
  ahead?: () => void
}

/** The row's own id in the page. */
export const rowId = (list: string, item: string) => `${list}-${item.replace(/[^\w-]+/g, '_')}`

/** What a step shows under the field. */
export interface View {
  /** What the field asks for. */
  ask: string
  items: Item[]
  /** The answer is on its way: the shapes of rows. */
  waiting?: boolean
  /** Why there is nothing, or what went wrong. */
  note?: { text: string; bad?: boolean }
  /** What is typed is a URL to call: its method is chosen beside it. */
  call?: boolean
  /** What is typed is not shown. */
  secret?: boolean
  /** All there is to know about the row in view: beside the list, where there is room and a pointer. */
  card?: (id: string) => ReactNode
  /** Work for an agent. */
  agent?: boolean
}
