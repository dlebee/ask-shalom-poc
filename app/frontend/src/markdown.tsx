// A small Markdown renderer for what agents say. It only ever builds text nodes and a fixed set of
// elements, never HTML from the text: that text is untrusted, and this page can call the Go backend.
import type { ComponentChildren } from 'preact'
import { Browser } from '@wailsio/runtime'

function Link({ href, children }: { href: string; children: ComponentChildren }) {
  // Opens in the browser, never in the app's own window.
  return <a href={href} title={href} onClick={(e) => { e.preventDefault(); void Browser.OpenURL(href) }}>{children}</a>
}

const inlineRE = /(`+)(.+?)\1(?!`)|\*\*(.+?)\*\*|(?<![\w*])\*(?!\s)([^*\n]+?)\*(?![\w*])|\[([^\]\n]+)\]\((https?:\/\/[^\s)]+)\)|(https?:\/\/[^\s<>()`]+[^\s<>()`.,;:!?'"])/

function inline(s: string): ComponentChildren[] {
  const out: ComponentChildren[] = []
  while (s) {
    const m = inlineRE.exec(s)
    if (!m) { out.push(s); break }
    if (m.index) out.push(s.slice(0, m.index))
    if (m[2] !== undefined) out.push(<code>{m[2]}</code>)
    else if (m[3] !== undefined) out.push(<strong>{inline(m[3])}</strong>)
    else if (m[4] !== undefined) out.push(<em>{inline(m[4])}</em>)
    else if (m[6] !== undefined) out.push(<Link href={m[6]}>{m[5]}</Link>)
    else out.push(<Link href={m[7]}>{m[7]}</Link>)
    s = s.slice(m.index + m[0].length)
  }
  return out
}

const lines = (ls: string[]) => ls.flatMap((l, i) => (i ? [<br />, ...inline(l)] : inline(l)))

const itemRE = /^\s*(?:([-*•])|(\d+)[.)])\s+(.*)$/

export function Markdown({ text }: { text: string }) {
  const src = text.split('\n')
  const out: ComponentChildren[] = []
  let i = 0
  while (i < src.length) {
    const l = src[i]
    if (!l.trim()) { i++; continue }
    const fence = /^\s*(`{3,}|~{3,})/.exec(l)
    if (fence) {
      const body: string[] = []
      for (i++; i < src.length && !src[i].trim().startsWith(fence[1]); i++) body.push(src[i])
      i++
      out.push(<pre><code>{body.join('\n')}</code></pre>)
      continue
    }
    const h = /^#{1,6}\s+(.*)$/.exec(l)
    if (h) { out.push(<h3>{inline(h[1])}</h3>); i++; continue }
    if (/^\s*([-*_])(\s*\1){2,}\s*$/.test(l)) { i++; continue }
    if (/^\s*\|.*\|\s*$/.test(l)) { // a table: keep its columns lined up as typed
      const body: string[] = []
      for (; i < src.length && /^\s*\|/.test(src[i]); i++) body.push(src[i])
      out.push(<pre><code>{body.join('\n')}</code></pre>)
      continue
    }
    if (l.startsWith('>')) {
      const body: string[] = []
      for (; i < src.length && src[i].startsWith('>'); i++) body.push(src[i].replace(/^>\s?/, ''))
      out.push(<blockquote>{lines(body)}</blockquote>)
      continue
    }
    const it = itemRE.exec(l)
    if (it) {
      const ordered = it[2] !== undefined
      const items: string[][] = []
      for (; i < src.length; i++) {
        const m = itemRE.exec(src[i])
        if (m && (m[2] !== undefined) === ordered) items.push([m[3]])
        else if (src[i].trim() && /^\s/.test(src[i]) && !m) items[items.length - 1].push(src[i].trim())
        else if (m && /^\s/.test(src[i])) items[items.length - 1].push(`${m[2] ? `${m[2]}.` : '•'} ${m[3]}`)
        else break
      }
      const lis = items.map((x, k) => <li key={k}>{lines(x)}</li>)
      out.push(ordered ? <ol start={Number(it[2])}>{lis}</ol> : <ul>{lis}</ul>)
      continue
    }
    const body: string[] = [l]
    for (i++; i < src.length && src[i].trim() && !/^(#{1,6}\s|>|\s*(```|~~~|\|))/.test(src[i]) && !itemRE.test(src[i]); i++) body.push(src[i])
    out.push(<p>{lines(body)}</p>)
  }
  return <div class="md">{out}</div>
}
