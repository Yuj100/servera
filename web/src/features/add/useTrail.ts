import { useRouter } from '@tanstack/react-router'
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { Step } from './steps'

/** A step, what was typed in it, and the row it was left by. */
export interface Frame {
  step: Step
  text: string
  /** A Compose file that was pasted or chosen: a field of one line cannot hold it. */
  file?: string
  left?: string
}

declare module '@tanstack/react-router' {
  interface HistoryState {
    /** The steps up to this entry of the browser's history, and how many entries before it are steps too. */
    add?: { trail: Frame[]; behind: number }
  }
}

const START: Frame = { step: { at: 'start' }, text: '' }
const REPOSITORIES: Frame = { step: { at: 'git', use: { for: 'app' } }, text: '' }

/** Back at the repositories, once an account was connected on the way: at the link that could not be read, or the list. */
export function atRepositories(trail: Frame[]): Frame[] {
  const unread = trail.findIndex((f) => f.step.at === 'unread')
  if (unread > 0) return trail.slice(0, unread)
  const git = trail.findIndex((f) => f.step.at === 'git')
  return git < 0 ? [START, REPOSITORIES] : [...trail.slice(0, git), { step: trail[git].step, text: '' }]
}

/**
 * The steps that were taken. On a page of its own they are the browser's as well: its Back and Forward,
 * and a phone's swipe, go through them.
 */
export function useTrail({ trip, page, onTurn, leaving }: { trip: boolean; page: boolean; onTurn: () => void; leaving: () => string | undefined }) {
  const { history } = useRouter()
  // Back from GitHub it goes on with the repositories.
  const [first] = useState<Frame[]>(() => (trip ? [START, REPOSITORIES] : [START]))
  const [trail, setTrail] = useState<Frame[]>(() => (page && history.location.state.add?.trail) || first)
  const [way, setWay] = useState<'in' | 'out'>()
  const [picked, pick] = useState<string>()
  const now = useRef(trail)
  useLayoutEffect(() => {
    now.current = trail
  })

  const show = useCallback(
    (to: Frame[], how?: 'in' | 'out', row?: string) => {
      onTurn()
      if (how) setWay(how)
      pick(row)
      setTrail(to)
    },
    [onTurn],
  )

  /** Where the browser is on its way to; what is there is replaced by this. */
  const settled = useRef<Frame[] | undefined>(undefined)
  const keep = useCallback((to: Frame[]) => history.replace(history.location.href, { ...history.location.state, add: { trail: to, behind: history.location.state.add?.behind ?? 0 } }), [history])
  useEffect(() => {
    if (!page) return
    const { pathname } = history.location
    return history.subscribe(({ location, action }) => {
      if (action.type === 'PUSH' || action.type === 'REPLACE' || location.pathname !== pathname) return
      if (settled.current) {
        keep(settled.current)
        settled.current = undefined
        return
      }
      const to = location.state.add?.trail ?? first
      show(to, to.length < now.current.length ? 'out' : 'in', to[to.length - 1].left)
    })
  }, [page, history, first, show, keep])

  const go = useCallback(
    (step: Step) => {
      const here = now.current
      const past = [...here.slice(0, -1), { ...here[here.length - 1], left: leaving() }]
      const to = [...past, { step, text: '' }]
      show(to, 'in')
      if (!page) return
      keep(past)
      // Or the next entry would take this one's place.
      history.flush()
      history.push(history.location.href, { add: { trail: to, behind: (history.location.state.add?.behind ?? 0) + 1 } })
    },
    [page, history, show, keep, leaving],
  )

  /** One step back, or an empty field; false when there is nothing left to go back from. */
  const back = useCallback(() => {
    const here = now.current
    const { text, file } = here[here.length - 1]
    if (here.length > 1) {
      if (page && history.location.state.add?.behind) history.back()
      else show(here.slice(0, -1), 'out', here[here.length - 2].left)
    } else if (file ?? text) show([START])
    else return false
    return true
  }, [page, history, show])

  const settle = useCallback(() => {
    const to = atRepositories(now.current)
    const steps = now.current.length - to.length
    show(to, 'out')
    if (!page) return
    if (steps > 0 && steps <= (history.location.state.add?.behind ?? 0)) {
      settled.current = to
      history.go(-steps)
    } else keep(to)
  }, [page, history, show, keep])

  const write = useCallback((text: string, file?: string) => show([...now.current.slice(0, -1), { ...now.current[now.current.length - 1], text, file }]), [show])

  return { trail, way, picked, pick, go, back, settle, write }
}
