import { PrismaClient } from '@prisma/client'

export const dynamic = 'force-dynamic'
const db = new PrismaClient()

export default async function Page() {
  if (!process.env.STRIPE_SECRET_KEY) throw new Error('STRIPE_SECRET_KEY is not set')
  await db.visit.create({ data: {} })
  const visits = await db.visit.count()
  return (
    <h1>
      {process.env.SHOP_NAME}: {visits} visits
    </h1>
  )
}
