import { Row } from '@/components/Pane'
import { NameLine } from './NameLine'

/** One address, whole: at the end of its row, or under the row's name when both do not fit. */
export function AddressRow({ title, address, note, tone, onPress }: { title: string; address: string; note?: string; tone?: 'warning' | 'danger'; onPress?: () => void }) {
  return (
    <Row title={<NameLine name={title} value={address} />} note={note} tone={tone} onPress={onPress}>
      {/* Where the others have a chevron, so that every address ends at one line. */}
      {!onPress && <span aria-hidden className="w-3" />}
    </Row>
  )
}
