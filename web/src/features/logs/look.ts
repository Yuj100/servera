import { useState } from 'react'

/** How someone wants lines drawn. It is remembered in this browser. */
export interface Look {
  /** Whole messages, over as many rows as they need. */
  wrap: boolean
  /** The fields of structured lines, after their message. */
  fields: boolean
  service: boolean
  /** Which replica wrote it: in a project, and in one service. */
  replica: boolean
  ownReplica: boolean
}

const KEY = 'servera.logs'
const FIRST: Look = { wrap: true, fields: true, service: true, replica: false, ownReplica: true }

function saved(): Look {
  try {
    return { ...FIRST, ...(JSON.parse(localStorage.getItem(KEY) ?? '{}') as Partial<Look>) }
  } catch {
    return FIRST
  }
}

export function useLook(): [Look, (patch: Partial<Look>) => void] {
  const [look, setLook] = useState(saved)
  const change = (patch: Partial<Look>) => {
    const next = { ...look, ...patch }
    setLook(next)
    try {
      localStorage.setItem(KEY, JSON.stringify(next))
    } catch {
      // Without storage it holds until the page is left.
    }
  }
  return [look, change]
}
