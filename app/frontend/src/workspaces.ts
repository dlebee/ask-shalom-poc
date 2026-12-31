// A place's sessions by the folder they work in.
import type { AgentView, SessionView, Workspace } from './api'

export const HOME = 'home'

export type Group = { name: string; path?: string; state: string; message: string; sessions: SessionView[] }

// The last used first. All that work or need you now count as equal, so they keep their places.
const used = (s: SessionView) => s.state === 'running' || s.state === 'needs-you' || s.waiting ? Infinity : s.active
const usedWithForks = (a: AgentView, s: SessionView) => Math.max(used(s), ...forksOf(a, s).map(used))
const usedIn = (a: AgentView, g: Group) => Math.max(-1, ...g.sessions.map((s) => usedWithForks(a, s)))
const order = (x: number, y: number, a: string, b: string) => x === y ? a.localeCompare(b) : y > x ? 1 : -1

// The folders of a place, also those without a session yet. A place that has only home has one group.
export function byWorkspace(a: AgentView): Group[] {
  const groups = new Map<string, Group>([[HOME, { name: HOME, state: '', message: '', sessions: [] }]])
  const add = (name: string, w?: Workspace) => {
    if (!groups.has(name)) groups.set(name, { name, state: w?.state ?? '', message: w?.message ?? '', sessions: [] })
    if (w?.path) groups.get(name)!.path = w.path
    return groups.get(name)!
  }
  for (const w of a.workspaces ?? []) add(w.name, w)
  for (const s of a.sessions ?? []) if (!parentOf(a, s)) add(s.workspace || HOME).sessions.push(s)
  for (const g of groups.values()) g.sessions.sort((x, y) => order(usedWithForks(a, x), usedWithForks(a, y), x.name, y.name))
  return [...groups.values()].sort((x, y) => order(usedIn(a, x), usedIn(a, y), x.name, y.name))
}

// A folder and who has sessions in it: the programs of this computer share its folders.
export type Part = { agent: AgentView; group: Group }
export type Folder = { key: string; name: string; parts: Part[] }

export const folderKey = (a: AgentView, g: Group) => isComputer(a) ? `here//${g.path ?? g.name}` : `${a.target}/${a.namespace}/${a.name}//${g.name}`

// The folders with sessions of all places together, each once. With keep only some of the sessions count.
export function recent(agents: AgentView[], keep: (a: AgentView, s: SessionView) => boolean = () => true): Folder[] {
  const all = new Map<string, Folder>()
  for (const agent of agents) for (const g of byWorkspace(agent)) {
    const group = { ...g, sessions: g.sessions.filter((s) => keep(agent, s)) }, key = folderKey(agent, g)
    if (!group.sessions.length) continue
    if (!all.has(key)) all.set(key, { key, name: g.name, parts: [] })
    all.get(key)!.parts.push({ agent, group })
  }
  const last = (f: Folder) => Math.max(...f.parts.map((p) => usedIn(p.agent, p.group))), named = (f: Folder) => `${f.name} ${f.parts[0].agent.name}`
  return [...all.values()].sort((x, y) => order(last(x), last(y), named(x), named(y)))
}

// The sessions of a folder, whoever has them, the last used first.
export const sessionsIn = (f: Folder) => f.parts.flatMap(({ agent, group }) => group.sessions.map((s) => ({ a: agent, s })))
  .sort((x, y) => order(usedWithForks(x.a, x.s), usedWithForks(y.a, y.s), x.s.name, y.s.name))

// needsYou: it asks something right now, or it stopped with something for you to do. Unseen: it finished, and you haven't
// looked at its answer.
export const shownState = (s: { state: string; waiting?: string; unseen?: boolean }) => s.waiting ? 'needs-you' : s.unseen ? 'unseen' : s.state
export const needsYou = (s: SessionView) => shownState(s) === 'needs-you'

// A session's parent is the one it was forked from, if that is listed. Forks are shown under it, also when
// they work in another folder.
const parentOf = (a: AgentView, s: SessionView) => s.parent ? a.sessions?.find((x) => x.name === s.parent && x !== s) : undefined
export const forksOf = (a: AgentView, s: SessionView) => (a.sessions ?? []).filter((x) => parentOf(a, x) === s)
  .sort((x, y) => order(used(x), used(y), x.name, y.name))

// madeFrom are those forked directly from a session, where forksOf has the whole family under its first.
export const madeFrom = (a: AgentView, s: SessionView) => {
  const from = (x: SessionView) => (x.from && a.sessions?.find((y) => y.name === x.from && y !== x)) || parentOf(a, x)
  return (a.sessions ?? []).filter((x) => from(x) === s)
}

// workspaceOf is what to call a session's workspace: nothing for home.
export const workspaceOf = (agents: AgentView[], p: { target: string; namespace: string; agent: string; session: string }) => {
  const a = agents.find((x) => x.target === p.target && x.namespace === p.namespace && x.name === p.agent)
  const w = a?.sessions?.find((s) => s.name === p.session)?.workspace
  return w && w !== HOME ? w : ''
}

// isComputer: the sessions there are the owner's own. Nothing opens one unless the owner picks it. New ones can be
// started where its program lets others do that (starts).
export const isComputer = (a: AgentView) => !!(a as { computer?: boolean }).computer
// canStop: what it does right now can be ended from here, and the session stays. One that is open in another program is stopped there.
export const canStop = (a: AgentView | undefined, s: { state: string; owner?: string } | undefined) => !!a?.starts && isComputer(a) && s?.state === 'running' && (a.program !== 'claude' || s.owner === 'shalom')
export const canStart = (a: AgentView) => a.phase === 'Ready' && (!isComputer(a) || !!a.starts)
