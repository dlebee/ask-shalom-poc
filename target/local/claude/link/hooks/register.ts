import type { EngineInterface, Register } from 'claude-code'

// Takes what the Ask Shalom app leaves for this session, messages and requests to archive or rename a session, and
// nothing else: no microphone, no network, and it reads nothing that is said here. The app's side is target/local/send.go
// and archive.go.
//
// While the session is open, <id>.json in ~/.shalom/claude says that it takes messages. Each file <id>.in/*.txt is
// one message, taken once, in the order of their names. For one that can't be delivered, <name>.refused says why.
// <name>.archive asks Claude Desktop to archive a session, or to bring one back, <name>.rename to give one another
// name; <name>.done says that it did.
//
// <name>.handover asks for the session itself. Only the user gives it, here in Claude: then <id>.shalom says that Ask
// Shalom has it, and this process ends, so that never two go on with one conversation. While that file is there, a
// session that Claude opens again takes no words, unless the user takes it back there. When the file goes, or Ask
// Shalom has worked on it meanwhile, that one ends too: Claude starts it again with all that was said. <id>.run has the
// process with which Ask Shalom works on it.
type $ = EngineInterface

let dir = '', id = '', pid = 0
let isAsking = false, isBusy = false, isTaking = false
let isAway = false // Ask Shalom has this session
let isLeaving = false

const about = () => `${dir}/${id}.json`
const box = () => `${dir}/${id}.in`
const away = () => `${dir}/${id}.shalom`

const announce = async ($: $) => {
  await $.fs.write(`${about()}.part`, JSON.stringify({ id, pid, can: 'archive handover rename' }))
  await $.fs.rename(`${about()}.part`, about())
}

const archive = async ($: $, at: string) => {
  const mine = `${at}.taken`
  try { await $.fs.rename(at, mine) } catch { return }
  const answer = at.slice(0, -'.archive'.length)
  try {
    const want = JSON.parse(await $.fs.read(mine)) as { session: string; archive: boolean }
    const r = await $.mcp.call('ccd_session_mgmt', want.archive ? 'archive_session' : 'unarchive_session',
      { session_id: want.session, ...(want.archive ? { reason: 'You chose Archive in Ask Shalom' } : {}) })
    if (r.isError) throw new Error(r.content.map(b => ('text' in b ? String(b.text) : '')).join(' '))
    await $.fs.write(`${answer}.done`, '')
  } catch (e) {
    await $.fs.write(`${answer}.refused`, why(e))
  } finally { await $.fs.remove(mine).catch(() => {}) }
}

const rename = async ($: $, at: string) => {
  const mine = `${at}.taken`
  try { await $.fs.rename(at, mine) } catch { return }
  const answer = at.slice(0, -'.rename'.length)
  try {
    const want = JSON.parse(await $.fs.read(mine)) as { session: string; title: string }
    const r = await $.mcp.call('ccd_session_mgmt', 'set_session_title', { session_id: want.session, title: want.title })
    if (r.isError) throw new Error(r.content.map(b => ('text' in b ? String(b.text) : '')).join(' '))
    await $.fs.write(`${answer}.done`, '')
  } catch (e) {
    await $.fs.write(`${answer}.refused`, why(e))
  } finally { await $.fs.remove(mine).catch(() => {}) }
}

const why = (e: unknown) => (e instanceof Error ? e.message : String(e)).replace(/\s+/g, ' ').slice(0, 400)

// leave ends this process as Ctrl+C does; Claude Desktop starts another when it needs one.
const leave = async ($: $) => {
  isLeaving = true
  if (pid) await $.process.run(['kill', '-INT', String(pid)])
}

const handOver = async ($: $, at: string) => {
  const mine = `${at}.taken`
  try { await $.fs.rename(at, mine) } catch { return }
  const answer = at.slice(0, -'.handover'.length)
  const refuse = (text: string) => $.fs.write(`${answer}.refused`, text)
  try {
    if (!pid) return await refuse('this Claude is too old for it')
    if (isAsking) return await refuse('it is asking you something. Answer that in Claude first')
    if (isBusy) return await refuse('it is still working. Try again once it is done')
    const yes = 'Hand it over'
    const said = await $.ui.ask('Hand this session over to Ask Shalom? It goes on there, and stays in your list here. You can take it back at any time.',
      { options: [yes, 'Keep it here'], header: 'Ask Shalom' }).catch(() => '')
    if (said !== yes) return await refuse('you kept it in Claude')
    if (isBusy) return await refuse('it has started working on something else')
    await $.fs.write(away(), '')
    isAway = true
    await $.fs.remove(about()).catch(() => {})
    await $.fs.write(`${answer}.done`, '')
    await leave($)
  } catch (e) { await refuse(why(e)) } finally { await $.fs.remove(mine).catch(() => {}) }
}

// While Ask Shalom works on the session, this process stops knowing all of it.
let isBehind = false
const isAtWork = async ($: $) => {
  const run = Number(await $.fs.read(`${dir}/${id}.run`).catch(() => ''))
  return run > 0 && (await $.process.run(['kill', '-0', String(run)])).exitCode === 0
}

// takeBack asks whoever writes here while Ask Shalom has the session. True: it is Claude's again, words and all. Otherwise
// this process has to end without a word: even the note of a refusal would go where the conversation was before Ask
// Shalom went on, and hide all that was said there.
let isOffering = false
const takeBack = async ($: $): Promise<boolean> => {
  isOffering = true
  const ask = (text: string, options: string[]) => $.ui.ask(text, { options, header: 'Ask Shalom' }).catch(() => '')
  const wait = () => ask('Ask Shalom is working on this session right now, so your message wasn\'t sent. Shall it finish first?', ['Yes, I\'ll wait', 'I\'ll go on there'])
  if (isBehind || (await isAtWork($))) { await wait(); return false }
  const yes = 'Take it back'
  if ((await ask('Ask Shalom has this session. Take it back to Claude, and send your message?', [yes, 'Leave it there'])) !== yes) return false
  if (isBehind || (await isAtWork($))) { await wait(); return false }
  await $.fs.remove(away()).catch(() => {}) // the app may just have given it back
  isAway = isOffering = false
  await announce($)
  return true
}

const take = async ($: $) => {
  if (!id || isTaking || isLeaving) return
  isTaking = true
  try {
    if (isAway) {
      const atWork = await isAtWork($)
      isBehind ||= atWork
      if (!isOffering && !atWork && (isBehind || !(await $.fs.exists(away())))) await leave($)
      return
    }
    if (!(await $.fs.exists(about()))) await announce($)
    if (!(await $.fs.exists(box()))) return
    const all = (await $.fs.list(box())).map(f => f.name)
    for (const name of all.filter(n => n.endsWith('.archive'))) void archive($, `${box()}/${name}`).catch(() => {}) // may wait for the user
    for (const name of all.filter(n => n.endsWith('.rename'))) void rename($, `${box()}/${name}`).catch(() => {}) // the same
    for (const name of all.filter(n => n.endsWith('.handover'))) void handOver($, `${box()}/${name}`).catch(() => {})
    const names = all.filter(n => n.endsWith('.txt')).sort()
    for (const name of names) {
      // One for later stays there until this is done, so that the user can still have it read sooner. Then one at a time.
      if (isBusy && !name.endsWith('.now.txt')) continue
      const at = `${box()}/${name}`, mine = `${at}.taken`
      try { await $.fs.rename(at, mine) } catch { continue } // the app took it back
      const text = await $.fs.read(mine)
      await $.fs.remove(mine)
      // A message must never land on a question that is the user's to answer.
      if (isAsking) await $.fs.write(`${at.slice(0, -4)}.refused`, 'it is asking you something')
      // One for now goes into the work at its next step, any other waits until that is done.
      else {
        void $.prompt.submit({ text: `From the user, through Ask Shalom: ${text}`, wait: !(isBusy && name.endsWith('.now.txt')) }).catch((e: unknown) => $.ui.log(`Ask Shalom's message didn't arrive: ${String(e)}`))
        if (!name.endsWith('.now.txt')) break
      }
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
    isAway = await $.fs.exists(away())
    if (!isAway) await announce($)
    $.clock.every(700, () => { void take($).catch(() => {}) })
    return started
  })
  on('session.state', async (_, e, next) => {
    isAsking = e.status === 'waiting'
    isBusy = e.status === 'busy'
    return next(e)
  })
  on('prompt.submit', async ($, e, next) => {
    if (!isAway) return next(e)
    if (await takeBack($)) return next(e)
    await leave($)
    return new Promise<never>(() => {})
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
