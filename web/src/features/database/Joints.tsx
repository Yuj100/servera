import { Fragment } from 'react'

/** A long name that breaks at its joints before it breaks anywhere. */
export function Joints({ text, at }: { text: string; at: RegExp }) {
  return text.split(at).map((part, i) => (
    <Fragment key={i}>
      {i > 0 && <wbr />}
      {part}
    </Fragment>
  ))
}
