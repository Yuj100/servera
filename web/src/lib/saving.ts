/*
 * What is being saved. A deploy takes what the server has, and a field saves when it is left, once
 * the press that left it is over. Where that press was on Deploy, the value would come after it.
 */
const edits = new Set<Promise<unknown>>()

/** Lets a deploy wait for this edit, however it ends. */
export function saving<T>(edit: Promise<T>): Promise<T> {
  const over = () => void edits.delete(edit)
  edits.add(edit)
  edit.then(over, over)
  return edit
}

/** Resolves once what was typed until now is saved. */
export async function saved(): Promise<void> {
  await new Promise((r) => setTimeout(r))
  while (edits.size > 0) await Promise.allSettled(edits)
}
