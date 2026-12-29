// A place's sessions by the folder they work in.
import type { AgentView, SessionView, Workspace } from './api'

export const HOME = 'home'

export type Group = { name: string; state: string; message: string; sessions: SessionView[] }

// Home first, then the others by name, also without a session yet. A place that has only home has one group.
export function byWorkspace(a: AgentView): Group[] {
  const groups = new Map<string, Group>([[HOME, { name: HOME, state: '', message: '', sessions: [] }]])
  const add = (name: string, w?: Workspace) => {
    if (!groups.has(name)) groups.set(name, { name, state: w?.state ?? '', message: w?.message ?? '', sessions: [] })
    return groups.get(name)!
  }
  for (const w of a.workspaces ?? []) add(w.name, w)
  for (const s of a.sessions ?? []) if (!parentOf(a, s)) add(s.workspace || HOME).sessions.push(s)
  const [home, ...rest] = [...groups.values()]
  return [home, ...rest.sort((x, y) => x.name.localeCompare(y.name))]
}

// A session's parent is the one it was forked from, if that is listed. Forks are shown under it, also when
// they work in another folder.
const parentOf = (a: AgentView, s: SessionView) => s.parent ? a.sessions?.find((x) => x.name === s.parent && x !== s) : undefined
export const forksOf = (a: AgentView, s: SessionView) => (a.sessions ?? []).filter((x) => parentOf(a, x) === s)

// workspaceOf is what to call a session's workspace: nothing for home.
export const workspaceOf = (agents: AgentView[], p: { target: string; namespace: string; agent: string; session: string }) => {
  const a = agents.find((x) => x.target === p.target && x.namespace === p.namespace && x.name === p.agent)
  const w = a?.sessions?.find((s) => s.name === p.session)?.workspace
  return w && w !== HOME ? w : ''
}

// isComputer: the sessions there are the owner's own. Nothing opens one unless the owner picks it, and new
// ones are started in Claude, not here.
export const isComputer = (a: AgentView) => !!(a as { computer?: boolean }).computer
export const canStart = (a: AgentView) => a.phase === 'Ready' && !isComputer(a)
