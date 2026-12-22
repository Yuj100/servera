import { Row } from '@/components/Pane'

/** One address: at the end of its row, or under its name where the screen is narrow. */
export function AddressRow({ title, address, note, tone, onPress }: { title: string; address: string; note?: string; tone?: 'warning' | 'danger'; onPress?: () => void }) {
  return (
    <Row
      title={
        <>
          {title}
          <span className="block font-normal break-all whitespace-normal text-fg-muted sm:hidden">{address}</span>
        </>
      }
      note={note}
      tone={tone}
      value={<span className="block max-w-96 truncate max-sm:hidden">{address}</span>}
      onPress={onPress}
    >
      {/* Where the others have a chevron, so that every address ends at one line. */}
      {!onPress && <span aria-hidden className="w-3 max-sm:hidden" />}
    </Row>
  )
}
