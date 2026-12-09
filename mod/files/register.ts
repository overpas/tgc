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

    const loopKey = 'tgc-loop-' + (await $.session.id())

    await $.store.set(loopKey, generation)

    const current = async () => {
      try {
        return (await $.store.get(loopKey)) === generation
      } catch {
        return false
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

    void serve()

    return result
  })
}
