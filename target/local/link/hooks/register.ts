import type { EngineInterface, Register } from 'claude-code'

// Takes the messages the Ask Shalom app leaves for this session, and nothing else: no microphone, no network,
// and it reads nothing that is said here. The app's side is target/local/send.go.
//
// While the session is open, <id>.json in ~/.shalom/claude says that it takes messages. Each file <id>.in/*.txt is
// one message, taken once, in the order of their names. For one that can't be delivered, <name>.refused says why.
type $ = EngineInterface

let dir = '', id = '', pid = 0
let isAsking = false, isTaking = false

const about = () => `${dir}/${id}.json`
const box = () => `${dir}/${id}.in`

const announce = async ($: $) => {
  await $.fs.write(`${about()}.part`, JSON.stringify({ id, pid }))
  await $.fs.rename(`${about()}.part`, about())
}

const take = async ($: $) => {
  if (!id || isTaking) return
  isTaking = true
  try {
    if (!(await $.fs.exists(about()))) await announce($)
    if (!(await $.fs.exists(box()))) return
    const names = (await $.fs.list(box())).map(f => f.name).filter(n => n.endsWith('.txt')).sort()
    for (const name of names) {
      const at = `${box()}/${name}`, mine = `${at}.taken`
      try { await $.fs.rename(at, mine) } catch { continue } // the app took it back
      const text = await $.fs.read(mine)
      await $.fs.remove(mine)
      // A message must never land on a question that is the user's to answer.
      if (isAsking) await $.fs.write(`${at.slice(0, -4)}.refused`, 'it is asking you something')
      else void $.prompt.submit({ text: `From the user, through Ask Shalom: ${text}` }).catch((e: unknown) => $.ui.log(`Ask Shalom's message didn't arrive: ${String(e)}`))
    }
  } finally { isTaking = false }
}

export const register: Register = on => {
  on('session.start', async ($, e, next) => {
    const started = await next(e)
    if (await $.env.get('ASK_SHALOM_INSIDE')) return started // Ask Shalom runs this one itself
    dir = `${(await $.env.get('ASK_SHALOM_DIR')) || `${await $.env.get('HOME')}/.shalom`}/claude`
    pid = Number(await $.env.get('CLAUDE_PID')) || Number((await $.process.hookEnv()).CLAUDE_PID)
    id = await $.session.id()
    await announce($)
    $.clock.every(700, () => { void take($).catch(() => {}) })
    return started
  })
  on('session.state', async (_, e, next) => {
    isAsking = e.status === 'waiting'
    return next(e)
  })
  on('session.end', async ($, e, next) => {
    if (id) {
      const was = about()
      id = ''
      await $.fs.remove(was).catch(() => {})
    }
    return next(e)
  })
}
