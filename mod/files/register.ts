import type { Register } from 'claude-code'

const socketPath = __SOCKET_PATH__
const origin = 'http://tgc'
const pollTimeoutMs = 35000
const answerTimeoutMs = 10000
const retryDelayMs = 4000
const sendTimeoutMs = 600000
const sendToolName = 'mcp__tgc__send_file'
const generation = Math.random().toString(36).slice(2)

let running = false

type SendInput = { path?: string; caption?: string; as_file?: boolean }

export const register: Register = (on) => {
  on('tool.run', { tool: sendToolName }, async ($, e) => {
    const input = e as unknown as SendInput

    try {
      const session = await $.session.id()
      const answer = await $.http.fetch(origin + '/send-file', {
        socketPath,
        timeoutMs: sendTimeoutMs,
        method: 'POST',
        body: JSON.stringify({
          session,
          path: input.path ?? '',
          caption: input.caption ?? '',
          asFile: input.as_file === true,
        }),
      })

      if (answer.status === 200) {
        return { result: String(JSON.parse(answer.text).text) }
      }
    } catch {
      return { result: 'tgc does not run, so the file was not sent.' }
    }

    return { result: 'tgc does not run, so the file was not sent.' }
  })

  on('session.start', async ($, e, next) => {
    await $.tool.register({
      name: 'send_file',
      description:
        'Sends a file of this Mac to the Telegram topic of this session, where the owner reads it on the phone. ' +
        'Use it when the owner asks for a file, a log, a chart or an image. An image goes as a photo; ' +
        'set as_file to send an image as a file, for the original quality, when the owner asks for it.',
      inputSchema: {
        type: 'object',
        properties: {
          path: {
            type: 'string',
            description: 'The path of the file: absolute, or relative to the session folder.',
          },
          caption: { type: 'string', description: 'A short text to show with the file.' },
          as_file: {
            type: 'boolean',
            description: 'Send an image as a file, not as a photo.',
          },
        },
        required: ['path'],
      },
      isDeferred: false,
    })

    const result = await next(e)

    if (running) {
      return result
    }

    running = true

    const loopKey = { plugin: 'tgc', key: 'loop' } as const

    const ask = (route: string, body: object, timeoutMs: number) =>
      $.http.fetch(origin + route, {
        socketPath,
        timeoutMs,
        method: 'POST',
        body: JSON.stringify(body),
      })

    const serve = async () => {
      let claimed = false

      while (true) {
        try {
          if (!claimed) {
            await $.state.set(loopKey, generation)

            claimed = true
          }

          const held = await $.state.get(loopKey)

          if (held.value !== undefined && held.value !== generation) {
            return
          }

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
