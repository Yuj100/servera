import { BucketTab } from './BucketTab'
import type { ServiceContext } from './ServicePage'

/** What a bucket shows first. */
export function BucketOverview({ ctx }: { ctx: ServiceContext }) {
  return <BucketTab ctx={ctx} />
}
