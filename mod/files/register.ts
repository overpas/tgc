import type { Register } from 'claude-code'

const socketPath = __SOCKET_PATH__
const origin = 'http://tgc'
const pollTimeoutMs = 35000
const answerTimeoutMs = 10000
const retryDelayMs = 4000
const generation = Math.random().toString(36).slice(2)

let running = false

export const register: Register = (on) => {
  on('session.start', async ($, e, next) => {
    const result = await next(e)

    if (running) {
      return result
    }

    running = true

    const claimed = new Set<string>()

    const current = async () => {
      try {
        const key = 'tgc-loop-' + (await $.session.id())
        const held = await $.store.get(key)

        if (held === undefined) {
          await $.store.set(key, generation)
        } else if (held !== generation) {
          return false
        }

        claimed.add(key)

        return true
      } catch {
        return false
      }
    }

    const release = async () => {
      for (const key of claimed) {
        try {
          if ((await $.store.get(key)) === generation) {
            await $.store.delete(key)
          }
        } catch {
          continue
        }
      }
    }

    const ask = (route: string, body: object, timeoutMs: number) =>
      $.http.fetch(origin + route, {
        socketPath,
        timeoutMs,
        method: 'POST',
        body: JSON.stringify(body),
      })

    const serve = async () => {
      while (await current()) {
        try {
          const session = await $.session.id()
          const answer = await ask('/next', { session }, pollTimeoutMs)

          if (answer.status === 200) {
            const prompt = JSON.parse(answer.text)
            let entered = false

            try {
              await $.prompt.submit({ text: prompt.text, asUser: true })
              entered = true
            } catch {
              entered = false
            }

            await ask('/result', { session, id: prompt.id, entered }, answerTimeoutMs)
          } else if (answer.status !== 204) {
            await $.clock.sleep(retryDelayMs)
          }
        } catch {
          await $.clock.sleep(retryDelayMs)
        }
      }
    }

    const firstKey = 'tgc-loop-' + (await $.session.id())

    await $.store.set(firstKey, generation)

    claimed.add(firstKey)

    void serve().finally(release)

    return result
  })
}
