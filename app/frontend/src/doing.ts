// What a session is doing, in a few words, from the last tool it used ("Bash: git push"). No model is asked.
export type Kind = 'write' | 'read' | 'run' | 'build' | 'work' | 'test' | 'push' | 'web' | 'think' | 'wait' | 'news' | 'idle' | 'asleep' | 'failed'
export type Doing = { kind: Kind; text: string }

const base = (path: string) => path.split(/[\\/]/).pop()?.trim() ?? ''
const file = (verb: string, path: string) => /^[\w.@ -]{1,40}$/.test(base(path)) ? `${verb} ${base(path)}` : `${verb} a file`

// One command each, from its first word on. Of several in a line the one furthest up here counts: it takes longest.
const commands: [RegExp, Kind, string][] = [
  [/^(go|cargo|npm|pnpm|yarn|bun|swift|make|dotnet)( run)? test\b|^(npx |pnpm |yarn |bunx |python3? -m )?(pytest|vitest|jest|playwright)\b/, 'test', 'Running tests'],
  [/^(npm|pnpm|yarn|bun|pip3?|uv|brew|cargo|go|apt(-get)?|python3? -m pip) (install|add|ci|get|i)\b/, 'build', 'Installing something'],
  [/^(go|cargo|npm|pnpm|yarn|bun|swift|dotnet|docker|docker buildx|docker compose|wails3?|npx vite|vite|gradle|\.\/gradlew)( run)? (build|package|bundle|assemble)\b|^(npx )?tsc\b|^(xcodebuild|make|cmake|gradle)\b|^((node|bash|sh|zsh|python3?) )?\S*build[\w-]*\.(m?js|ts|sh|py)\b/, 'build', 'Building'],
  [/^git( -C \S+)? (push|tag)\b/, 'push', 'Pushing to git'],
  [/^gh (pr|release|issue|run|api)\b/, 'push', 'Working on GitHub'],
  [/^git( -C \S+)? commit\b/, 'push', 'Committing'],
  [/^(kubectl|kvo|kvoadm|ssh|scp|rsync|terraform|helm|ansible\S*)\b/, 'run', 'Working on a server'],
  [/^(curl|wget)\b/, 'web', 'Fetching from the web'],
  [/^((cat|echo|printf)\b.*[^\d&]>\s*(?!\/dev\/null)[^&\s]|tee\b|sed -i)/, 'write', 'Writing a file'],
  [/^(ls|cat|head|tail|grep|rg|find|sed -n|wc|git( -C \S+)? (log|diff|show|status))\b/, 'read', 'Looking through files'],
]

const before = /^((sudo|nohup|time|exec|env|then|do|else|if|while|!|\{|timeout \S+|\w+=("[^"]*"|'[^']*'|\S*))\s+)+/
function command(line: string): Doing {
  const each = line.split(/&&|\|\||[;|\n()]|(?<![>&\d])&(?!>)/).map((p) => p.trim().replace(before, ''))
  const c = commands.find(([like]) => each.some((p) => like.test(p)))
  return c ? { kind: c[1], text: c[2] } : { kind: 'run', text: 'Running a command' }
}

// Of several tools at once, the one that says most.
const telling: Kind[] = ['test', 'build', 'push', 'write', 'web', 'run', 'read', 'work', 'think']
export const doingAll = (steps: string[]): Doing => steps.map(doing).reduce((a, b) => (telling.indexOf(b.kind) < telling.indexOf(a.kind) ? b : a))

export function doing(step: string): Doing {
  const i = step.indexOf(':')
  const name = (i < 0 ? step : step.slice(0, i)).trim().toLowerCase(), input = i < 0 ? '' : step.slice(i + 1).trim()
  if (/^(bash|execute|shell|run_terminal|run_command|terminal)/.test(name)) {
    return command(input)
  }
  if (name.startsWith('mcp__')) {
    if (/browser|chrome|computer-use/.test(name)) return { kind: 'web', text: 'Using a browser or an app' }
    if (/plan|wrap_up/.test(name)) return { kind: 'think', text: 'Planning' }
    return { kind: 'work', text: 'Using a connected tool' }
  }
  if (/web|fetch/.test(name)) return { kind: 'web', text: /search/.test(name) ? 'Searching the web' : 'Reading a web page' }
  if (/^(edit|write|multiedit|notebookedit|create|search_replace|apply_patch)/.test(name)) return { kind: 'write', text: file('Writing', input) }
  if (/^(read|view)/.test(name)) return { kind: 'read', text: file('Reading', input) }
  if (/grep|glob|search|^ls$|list/.test(name)) return { kind: 'read', text: 'Searching the code' }
  if (/agent|^task$/.test(name)) return { kind: 'work', text: 'Working with helpers' }
  if (/todo|task|plan/.test(name)) return { kind: 'think', text: 'Planning' }
  return { kind: 'work', text: 'Working' }
}
