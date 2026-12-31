// The Go UI boundary answers 429 above four concurrent requests. Queue in the browser
// so one page with several panels does not report a false "unavailable".
const maxActive = 3
let active = 0
const waiting: (() => void)[] = []

export async function limited<T>(run: () => Promise<T>): Promise<T> {
  // A finishing request hands its slot straight to the next one in the queue.
  if (active >= maxActive) await new Promise<void>((resolve) => waiting.push(resolve))
  else active++
  try {
    return await run()
  } finally {
    const next = waiting.shift()
    if (next) next()
    else active--
  }
}
