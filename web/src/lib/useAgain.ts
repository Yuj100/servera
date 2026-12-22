import { useState } from 'react'

/** Asks again for what could not be read: whether it does so now, and how to begin. */
export function useAgain(ask: (() => unknown) | undefined): [boolean, () => void] {
  const [trying, setTrying] = useState(false)
  const again = async () => {
    setTrying(true)
    try {
      await ask?.()
    } finally {
      setTrying(false)
    }
  }
  return [trying, () => void again()]
}
