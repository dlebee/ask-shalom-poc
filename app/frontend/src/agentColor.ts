// Each agent has a color of its own, kept on this device so that it stays when others come and go. None of
// them is one a session's state has (gold, blue, olive, red).
const colors = ['#7A5BB0', '#1B7B77', '#B0467B', '#8A5E3C', '#4F5BC4', '#5B6B7F', '#94429E', '#2E7D54']
const store = 'agent.colors'

let known: Record<string, number> = {}
try { known = JSON.parse(localStorage.getItem(store) ?? '{}') ?? {} } catch { /* start over */ }

// agentColor gives a new agent the color that the fewest have.
export function agentColor(a: { target: string; namespace: string; name: string }): string {
  const key = `${a.target}/${a.namespace}/${a.name}`
  if (known[key] === undefined) {
    const uses = colors.map((_, i) => Object.values(known).filter((x) => x % colors.length === i).length)
    known[key] = uses.indexOf(Math.min(...uses))
    localStorage.setItem(store, JSON.stringify(known))
  }
  return colors[known[key] % colors.length]
}
