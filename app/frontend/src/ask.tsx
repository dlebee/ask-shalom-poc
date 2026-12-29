// What a session asks: a line of words, then what it wants to do, all of it, as code you can read.
import type { ComponentChildren } from 'preact'
import { useState } from 'preact/hooks'
import { Markdown } from './markdown'
import { Shell } from './shell'

// The words can't hold a line break, so the first fence is ours; what it wants to do goes to the very end.
const askRE = /^([^\n]*)\n\n```(sh|json|md)\n([\s\S]*)\n```$/
const shown = 10 // lines, before you ask for the rest

export function askLine(text: string): string {
  const m = askRE.exec(text)
  if (!m) return text
  const why = /It says: “(.*)”$/.exec(m[1])
  return why ? why[1] : `${m[1]} ${m[3].split('\n')[0]}`
}

export function Ask({ text }: { text: string }): ComponentChildren {
  const [all, setAll] = useState(false)
  const m = askRE.exec(text)
  if (!m) return <span>{text}</span>
  const [, words, kind, what] = m
  const [, title, why] = /^(.*?)(?: It says: “(.*)”)?$/.exec(words)!
  const lines = what.split('\n')
  // A long line takes several: count what you'd see, roughly.
  const tall = lines.reduce((n, l) => n + 1 + Math.floor(l.length / 90), 0) > shown + 3
  return (
    <div class="ask-what">
      <b>{title}</b>
      {why && <span>{why}</span>}
      {kind === 'md' ? <Markdown text={what} /> : (
        <pre class={`ask-code${tall && !all ? ' folded' : ''}`}><code><Shell text={what} /></code></pre>
      )}
      {kind !== 'md' && tall && (
        <button type="button" class="ask-all" aria-expanded={all} onClick={() => setAll(!all)}>
          {all ? 'Show less' : lines.length > 1 ? `Show all ${lines.length} lines` : 'Show all of it'}
        </button>
      )}
    </div>
  )
}
