import { describe, expect, it } from 'vitest'
import { saved, saving } from './saving'

describe('saved', () => {
  it('waits for an edit that a press on Deploy began, and for the one queued behind it', async () => {
    const done: string[] = []
    const answer = (what: string) => new Promise<void>((r) => setTimeout(() => r(void done.push(what)), 5))
    // The field saves in a timer of its own, set before the deploy asks.
    setTimeout(() => {
      const first = saving(answer('first'))
      void saving(first.then(() => answer('second')))
    })
    await saved()
    expect(done).toEqual(['first', 'second'])
  })

  it('does not wait for one that failed, and leaves the failure to who saved', async () => {
    const edit = saving(Promise.reject(new Error('no')))
    await saved()
    await expect(edit).rejects.toThrow('no')
  })
})
