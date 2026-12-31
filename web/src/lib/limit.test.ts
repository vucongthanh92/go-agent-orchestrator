import { expect, it } from 'vitest'
import { limited } from './limit'

it('runs at most three requests at once and continues after a failure', async () => {
  let active = 0
  let peak = 0
  const job = (fail: boolean) => async () => {
    peak = Math.max(peak, ++active)
    await new Promise((resolve) => setTimeout(resolve, 5))
    active--
    if (fail) throw new Error('failed')
    return 'ok'
  }
  const results = await Promise.allSettled([0, 1, 2, 3, 4, 5, 6].map((n) => limited(job(n === 1))))
  expect(peak).toBe(3)
  expect(results.filter((result) => result.status === 'fulfilled')).toHaveLength(6)
})
