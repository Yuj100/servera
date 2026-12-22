import { ListTree, Table2 } from 'lucide-react'
import { IconButton } from '@/components/ui/IconButton'
import type { Shape } from './useShape'

/** Documents as a tree or as a table: the button shows the other one. */
export function ShapeButton({ shape, onShape }: { shape: Shape; onShape: (s: Shape) => void }) {
  return (
    <IconButton label={shape === 'tree' ? 'Show as Table' : 'Show as Tree'} onClick={() => onShape(shape === 'tree' ? 'table' : 'tree')}>
      {shape === 'tree' ? <Table2 className="size-[18px]" /> : <ListTree className="size-[18px]" />}
    </IconButton>
  )
}
