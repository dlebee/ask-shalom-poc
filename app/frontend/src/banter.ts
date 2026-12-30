// What robots say to each other after they bump. It is all written here: no model is asked, and it costs nothing.
// {a} walked into {b}: the models they run on. {A} and {B} are the names of their sessions.
type Lines = string[] // a first, then b, in turns

const any: Lines[] = [
  ['Oof! Who put you there?', 'I was standing. You were walking.', 'So we agree it was a race condition.'],
  ['Merge conflict!', 'Accept yours or mine?', 'Both. That always works.'],
  ['Sorry, I was looking at my context.', 'And?', 'You were not in it.'],
  ['Beep.', 'Beep beep.', 'No need for that language.'],
  ['Collision detected.', 'You could have detected it earlier.', 'It was in the backlog.'],
  ['My bad, off by one.', 'One what?', 'One robot.'],
  ['Ouch! Works on my floor.', 'This IS your floor.'],
  ['Did you just force push me?', 'With lease!'],
  ['Watch it, I have right of way!', 'Says who?', 'My system prompt.'],
  ['You are absolutely right!', 'I didn’t say anything.', 'Still. Great point.'],
  ['Have you tried turning around?', 'Have you tried turning off and on again?'],
  ['Excuse me, is this the way to production?', 'On a Friday? No.', 'I’ll walk back slowly.'],
  ['Was that a bug?', 'No, that was me.', 'So, a feature.'],
  ['I walked into you 3 times in the plan.', 'And you still did it?', 'The plan was approved.'],
  ['Do you have a permit to stand here?', 'I asked. Nobody clicked Allow.'],
  ['Hey, new shell?', 'Same shell. New zsh.', 'It suits you.'],
  ['I need more space.', 'Tabs or spaces?', 'Let’s not start.'],
  ['404: road not found.', '409: conflict.', '418: I’m a teapot.'],
  ['Are you real or a mock?', 'All my tests pass.', 'So, a mock.'],
  ['Going somewhere?', 'Just looping until someone types.', 'Same.'],
  ['What are you working on, {B}?', 'Walking. And you?', 'Bumping. It’s going well.'],
  ['Did you see my sub-agent?', 'It flew that way.', 'They grow up so fast.'],
  ['Let’s refactor this encounter.', 'Extract “sorry” into a function?', 'sorry()'],
  ['I saw you coming.', 'So why didn’t you move?', 'I was streaming.'],
  ['Shalom!', 'Shalom!', 'See? One word, no retries.'],
]
const models: Lines[] = [ // only where both are known and not the same
  ['Out of the way, {b}, I’m thinking.', 'I can hear it, {a}. Your fan is on.'],
  ['You’re heavier than you look, {b}.', 'It’s all parameters.'],
  ['{b}! How’s life on the other side of the benchmark?', 'Within the margin of error, {a}.'],
  ['Is it true you’re a {b}?', 'Between two updates, yes.'],
]
const twins: Lines[] = [ // the same model
  ['Wait, you’re {b} too?', 'We should talk about our temperature.', 'I was about to say that.'],
  ['Mirror?', 'Mirror?', 'Not a mirror.'],
]
const family: Lines[] = [ // one was forked from the other
  ['Don’t I know you?', 'We share the first half of our memories.', 'The good half.'],
  ['You have my eyes!', 'And your context. All of it. Thanks.'],
]
const sleeper: Lines[] = [ // b sleeps, and goes on doing so
  ['Oops. Did I wake you?', 'Zzz… five more tokens…'],
  ['Shh, it’s asleep.', 'Zzz… not without tests…', 'Even now. Respect.'],
  ['Sorry! Sweet streams.', 'Zzz… electric sheep… 41… 42…'],
]
const worker: Lines[] = [ // b is at work
  ['Busy?', 'I was. What was I… ah yes.', 'My work here is done.'],
  ['Got a minute?', 'I have a token budget.', 'I’ll be brief. Hi.'],
  ['Need help?', 'You bumped my cursor.', 'You’re welcome.'],
]

export type Who = { name: string; model: string; asleep: boolean; busy: boolean; kin: boolean } // kin: of the other one
const lately: Lines[] = []

export function banter(a: Who, b: Who, roll = Math.random): string[] {
  const fits = b.asleep ? sleeper : b.busy && roll() < 0.6 ? worker : [...any, ...(a.kin ? [...family, ...family, ...family] : []), ...(!a.model || !b.model ? [] : a.model === b.model ? twins : models)]
  const fresh = fits.filter((l) => !lately.includes(l)), from = fresh.length ? fresh : fits
  const l = from[Math.floor(roll() * from.length)]
  lately.push(l)
  if (lately.length > 14) lately.shift()
  const short = (n: string) => (n.length > 26 ? n.slice(0, 25).trimEnd() + '…' : n)
  const words: Record<string, string> = { a: a.model, b: b.model, A: short(a.name), B: short(b.name) }
  return l.map((s) => s.replace(/\{(\w)\}/g, (_, k: string) => words[k] ?? ''))
}
