// Package bullmq is a port of the parts of bullmq (the version upstream
// Medusa depends on, see VERSION) used by the Medusa Redis modules: queues,
// jobs (deduplication, priorities up to 2^21 - 1), workers (retries,
// backoff, delays, stalled jobs, locks) and job schedulers
// (upsertJobScheduler / removeJobScheduler, which replaced the repeatable
// jobs of bullmq 5 and take over a legacy repeatable job stored under the
// same key). It runs bullmq's own Lua commands (commands/, copied from the
// bullmq build by extract-commands.mjs; bullmq is MIT licensed, see LICENSE)
// with the same keys and arguments, so that Go and Node.js processes can
// share the same queues and schedulers.
package bullmq
