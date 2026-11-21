// Node.js side of the caching-redis interop test: the upstream
// RedisCachingProvider (built @medusajs/caching-redis of the reference
// checkout) sets tagged entries with an identity hasher.
//   node interop.js <reference dir> <redis url> { prefix, tag, entries: [{ key, ttl }] }
const path = require("path")
const [reference, redisUrl, raw] = process.argv.slice(2)
const Redis = require(path.join(reference, "node_modules/ioredis"))
const { RedisCachingProvider } = require(path.join(
  reference,
  "packages/modules/providers/caching-redis/dist/services/redis-cache"
))
const input = JSON.parse(raw)

async function main() {
  const redisClient = new Redis(redisUrl)
  const provider = new RedisCachingProvider({
    redisClient,
    prefix: input.prefix,
    hasher: (value) => value,
    logger: console,
  })
  for (const e of input.entries) {
    await provider.set({ key: e.key, data: { key: e.key }, ttl: e.ttl, tags: [input.tag] })
  }
  await redisClient.quit()
  process.stdout.write("{}", () => process.exit(0))
}

main().catch((e) => {
  console.error(e)
  process.exit(1)
})
