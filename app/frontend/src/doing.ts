// What a session is doing, in a few words, from the last tool it used ("Bash: git push"). No model is asked.
export type Kind = 'write' | 'read' | 'run' | 'build' | 'test' | 'push' | 'web' | 'think' | 'wait' | 'idle' | 'asleep' | 'failed'
export type Doing = { kind: Kind; text: string }

const base = (path: string) => path.split(/[\\/]/).pop()?.trim() ?? ''
const file = (verb: string, path: string) => /^[\w.@ -]{1,40}$/.test(base(path)) ? `${verb} ${base(path)}` : `${verb} a file`

const commands: [RegExp, Kind, string][] = [
  [/\bgit push\b/, 'push', 'Pushing to git'],
  [/\bgh (pr|release)\b|\bgit tag\b/, 'push', 'Working on GitHub'],
  [/\bgit commit\b/, 'push', 'Committing'],
  [/\b(go|cargo|npm|pnpm|yarn|bun|swift|make|dotnet)( run)? test\b|\b(pytest|vitest|jest|playwright)\b/, 'test', 'Running tests'],
  [/\b(npm|pnpm|yarn|bun|pip3?|uv|brew|apt(-get)?) (install|add|ci)\b/, 'build', 'Installing something'],
  [/\b(build|tsc|xcodebuild|docker build|package)\b/, 'build', 'Building'],
  [/\b(kubectl|kvo|kvoadm|ssh|terraform|helm|ansible\S*)\b/, 'run', 'Working on a server'],
  [/\b(curl|wget)\b/, 'web', 'Fetching from the web'],
  [/^\s*(cd [^;&]+(;|&&)\s*)?(ls|cat|head|tail|grep|rg|find|sed -n|wc|git (log|diff|show|status))\b/, 'read', 'Looking through files'],
]

export function doing(step: string): Doing {
  const i = step.indexOf(':')
  const name = (i < 0 ? step : step.slice(0, i)).trim().toLowerCase(), input = i < 0 ? '' : step.slice(i + 1).trim()
  if (/^(bash|execute|shell|run_terminal|run_command|terminal)/.test(name)) {
    const c = commands.find(([like]) => like.test(input))
    return c ? { kind: c[1], text: c[2] } : { kind: 'run', text: 'Running a command' }
  }
  if (name.startsWith('mcp__')) {
    if (/browser|chrome|computer-use/.test(name)) return { kind: 'web', text: 'Using a browser or an app' }
    if (/plan|wrap_up/.test(name)) return { kind: 'think', text: 'Planning' }
    return { kind: 'run', text: 'Using a connected tool' }
  }
  if (/web|fetch/.test(name)) return { kind: 'web', text: /search/.test(name) ? 'Searching the web' : 'Reading a web page' }
  if (/^(edit|write|multiedit|notebookedit|create|search_replace|apply_patch)/.test(name)) return { kind: 'write', text: file('Writing', input) }
  if (/^(read|view)/.test(name)) return { kind: 'read', text: file('Reading', input) }
  if (/grep|glob|search|^ls$|list/.test(name)) return { kind: 'read', text: 'Searching the code' }
  if (/agent|^task$/.test(name)) return { kind: 'think', text: 'Working with helpers' }
  if (/todo|task|plan/.test(name)) return { kind: 'think', text: 'Planning' }
  return { kind: 'run', text: 'Working' }
}
