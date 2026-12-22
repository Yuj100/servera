import fastify from 'fastify'
import Redis from 'ioredis'

const redis = new Redis(process.env.REDIS_URL ?? 'redis://localhost:6379/2')
const app = fastify()
app.get('/', () => redis.incr('n'))
app.listen({ port: 3000 })
