import * as RD from '@radix-ui/react-dialog'
import { useEffect, useRef, type ComponentProps } from 'react'
import { DOUBLE_CLICK } from '@/lib/motion'
import { swallowSecond } from '@/lib/secondClick'

/**
 * The page behind a dialog. A press on it closes the dialog, but not the second half of the double
 * click that opened it, which presses nothing in the dialog either.
 */
export function DialogOverlay(props: ComponentProps<typeof RD.Overlay>) {
  const opened = useRef(-DOUBLE_CLICK)
  useEffect(() => {
    opened.current = performance.now()
    swallowSecond()
  }, [])
  return (
    <RD.Overlay
      {...props}
      onPointerDown={(e) => {
        if (e.timeStamp - opened.current < DOUBLE_CLICK) e.stopPropagation()
      }}
      // What was just given the keyboard keeps it.
      onMouseDown={(e) => e.preventDefault()}
    />
  )
}
