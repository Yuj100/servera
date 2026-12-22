import { useState } from 'react'
import { HIDDEN, ShowButton, Value } from '@/components/ConnectFacts'
import { Fact, Facts } from '@/components/Fact'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { Segmented } from '@/components/ui/Tabs'
import { useCopy } from '@/lib/clipboard'
import type { BucketInfo } from '@/lib/types'
import { Joints } from '../database/Joints'
import { bucketFacts, bucketLines, type BucketWay } from './bucketConnection'

/** What any S3 client asks for, ready to copy, as a database's Connect has it. `first` when nothing else is to be done. */
export function BucketConnect({ name, b, first }: { name: string; b: BucketInfo; first: boolean }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button variant={first ? 'primary' : 'secondary'} onClick={() => setOpen(true)}>
        Connect
      </Button>
      <DialogRoot open={open} onOpenChange={setOpen}>
        <DialogContent size="lg" title={`Connect to ${name}`}>
          <Ways name={name} b={b} />
        </DialogContent>
      </DialogRoot>
    </>
  )
}

function Ways({ name, b }: { name: string; b: BucketInfo }) {
  const [way, setWay] = useState<BucketWay>('values')
  const [shown, setShown] = useState(false)
  const facts = bucketFacts(name, b, way)
  const { copied, copy } = useCopy(bucketLines(facts))
  return (
    <div className="flex flex-col gap-3">
      {/* References are for the variables of a service, which only those who see the keys may write. */}
      {b.secretAccessKey && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <Segmented
            label="As"
            value={way}
            onChange={setWay}
            options={[
              { value: 'values', label: 'Values' },
              { value: 'references', label: 'References' },
            ]}
          />
          <Button size="sm" onClick={copy}>
            {copied ? 'Copied' : 'Copy All'}
          </Button>
        </div>
      )}
      <Facts>
        {facts.map((f) =>
          f.key === 'SECRET_ACCESS_KEY' && way === 'values' ? (
            <Value key={f.key} name={f.name} text={f.text} shown={shown ? f.text : HIDDEN}>
              <ShowButton shown={shown} onChange={setShown} />
            </Value>
          ) : (
            <Value key={f.key} name={f.name} text={f.text} shown={way === 'references' ? <Joints text={f.text} at={/(?=\.)|(?<=_)/} /> : undefined} />
          ),
        )}
        <Fact name="URL style">
          <span className="text-fg-muted">Path</span>
        </Fact>
      </Facts>
    </div>
  )
}
