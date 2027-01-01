// A small Markdown renderer for what agents say. It only ever builds text nodes and a fixed set of
// elements, never HTML from the text: that text is untrusted, and this page can call the Go backend.
import type { ComponentChildren } from 'preact'
import { Browser } from '@wailsio/runtime'
import { Shell } from './shell'
import { useFile } from './screens/Files'
import { Runnable } from './screens/Run'

function Link({ href, children }: { href: string; children: ComponentChildren }) {
  // Opens in the browser, never in the app's own window.
  return <a href={href} title={href} onClick={(e) => { e.preventDefault(); void Browser.OpenURL(href) }}>{children}</a>
}

// Code, and a link to a file, open the file when it is one the session made or read.
function Code({ text }: { text: string }) {
  const file = useFile(text)
  return file ? <button type="button" class="path-link" title={`Open ${text}`} onContextMenu={file.menu} onClick={(e) => { e.stopPropagation(); file.open() }}><code>{text}</code></button> : <code>{text}</code>
}

function FileLink({ path, children }: { path: string; children: ComponentChildren }) {
  const file = useFile(path)
  return file ? <button type="button" class="path-link" title={`Open ${path}`} onContextMenu={file.menu} onClick={(e) => { e.stopPropagation(); file.open() }}>{children}</button> : <>{children}</>
}

const inlineRE = /\[([^\]\n]+)\]\(((?:~?\/|\.{0,2}\/)?[^\s():]+\.[A-Za-z0-9]{1,6})\)|((?:~\/|\/)[\w.@+-]+(?:\/[\w.@+-]+)*\.[A-Za-z][A-Za-z0-9]{0,5}(?![\w/]))|(`+)(.+?)\4(?!`)|\*\*(.+?)\*\*|(?<![\w*])\*(?!\s)([^*\n]+?)\*(?![\w*])|\[([^\]\n]+)\]\((https?:\/\/[^\s)]+)\)|(https?:\/\/[^\s<>()`]+[^\s<>()`.,;:!?'"])/

// A link's text is often the path again, in backticks.
const plainCode = (s: string) => { const c = /^`+(.+?)`+$/.exec(s); return c ? <code>{c[1]}</code> : s }

function inline(s: string): ComponentChildren[] {
  const out: ComponentChildren[] = []
  s = s.replace(/!(?=\[[^\]\n]*\]\()/g, '').replace(/\[([^\]\n]+)\]\(#[^)\s]*\)/g, '$1') // a picture is a link to it, a place in the text just its words
  while (s) {
    const m = inlineRE.exec(s)
    if (!m) { out.push(s); break }
    if (m.index) out.push(s.slice(0, m.index))
    if (m[2] !== undefined) out.push(<FileLink path={m[2]}>{plainCode(m[1])}</FileLink>)
    else if (m[3] !== undefined) out.push(<FileLink path={m[3]}>{m[3]}</FileLink>)
    else if (m[5] !== undefined) out.push(<Code text={m[5]} />)
    else if (m[6] !== undefined) out.push(<strong>{inline(m[6])}</strong>)
    else if (m[7] !== undefined) out.push(<em>{inline(m[7])}</em>)
    else if (m[9] !== undefined) out.push(<Link href={m[9]}>{m[8]}</Link>)
    else out.push(<Link href={m[10]}>{m[10]}</Link>)
    s = s.slice(m.index + m[0].length)
  }
  return out
}

const lines = (ls: string[]) => ls.flatMap((l, i) => (i ? [<br />, ...inline(l)] : inline(l)))

const itemRE = /^(\s*)([-*•+]|\d+[.)])(\s+)(.*)$/
const ruleRE = /^\s*([-*_])(\s*\1){2,}\s*$/
const indent = (l: string) => l.length - l.trimStart().length

// The cells of a table's row; a | in code or after a \ is part of the text.
function cells(l: string): string[] {
  const out = ['']
  let code = false
  const t = l.trim().replace(/^\|/, '').replace(/(?<!\\)\|$/, '')
  for (let i = 0; i < t.length; i++) {
    if (t[i] === '\\' && t[i + 1] === '|') { out[out.length - 1] += '|'; i++; continue }
    if (t[i] === '`') code = !code
    if (t[i] === '|' && !code) out.push('')
    else out[out.length - 1] += t[i]
  }
  return out.map((c) => c.trim())
}

// An item: its own words, with a box when it is a task, then whatever else is in it.
function item(body: string[]): ComponentChildren[] {
  let n = 1
  while (n < body.length && body[n].trim() && !itemRE.test(body[n]) && !/^\s*(`{3,}|~{3,}|\||>)/.test(body[n])) n++
  const task = /^\[([ xX])\]\s+(.*)$/.exec(body[0])
  const own = lines([task ? task[2] : body[0], ...body.slice(1, n).map((l) => l.trim())])
  return [...(task ? [<input type="checkbox" disabled checked={task[1] !== ' '} aria-label={task[1] !== ' ' ? 'Done' : 'Not done'} />, ' '] : []), ...own, ...blocks(body.slice(n))]
}

function blocks(src: string[]): ComponentChildren[] {
  const out: ComponentChildren[] = []
  let i = 0
  const title = (level: number, text: string) => { const H = `h${Math.min(6, level + 1)}` as 'h2'; out.push(<H class={`t${level}`}>{inline(text)}</H>) } // the window has its own h1
  while (i < src.length) {
    const l = src[i]
    if (!l.trim()) { i++; continue }
    const fence = /^\s*(`{3,}|~{3,})\s*(\w*)/.exec(l)
    if (fence) {
      const body: string[] = [], off = indent(l)
      for (i++; i < src.length && !src[i].trim().startsWith(fence[1]); i++) body.push(src[i].slice(Math.min(off, indent(src[i]))))
      i++
      const code = body.join('\n')
      out.push(/^(sh|bash|zsh|shell)$/.test(fence[2]) ? <Runnable command={code}><pre><code><Shell text={code} /></code></pre></Runnable> : <pre><code>{code}</code></pre>)
      continue
    }
    const h = /^(#{1,6})\s+(.*?)(\s+#+)?\s*$/.exec(l)
    if (h) { title(h[1].length, h[2]); i++; continue }
    if (ruleRE.test(l)) { out.push(<hr />); i++; continue }
    if (/^\s*\|.*\|\s*$/.test(l)) {
      const body: string[] = []
      for (; i < src.length && /^\s*\|/.test(src[i]); i++) body.push(src[i])
      const marks = body.length > 1 ? cells(body[1]) : []
      if (marks.length && marks.every((c) => /^:?-+:?$/.test(c))) {
        const side = marks.map((c) => (c.endsWith(':') ? (c.startsWith(':') ? 'center' : 'right') : undefined))
        const row = (r: string, T: 'th' | 'td') => { const cs = cells(r); return <tr>{marks.map((_, k) => <T style={{ textAlign: side[k] }}>{inline(cs[k] ?? '')}</T>)}</tr> }
        out.push(<div class="md-table"><table><thead>{row(body[0], 'th')}</thead><tbody>{body.slice(2).map((r) => row(r, 'td'))}</tbody></table></div>)
      } else out.push(<pre><code>{body.join('\n')}</code></pre>) // drawn with lines: as typed
      continue
    }
    if (l.startsWith('>')) {
      const body: string[] = []
      for (; i < src.length && src[i].startsWith('>'); i++) body.push(src[i].replace(/^>\s?/, ''))
      out.push(<blockquote>{blocks(body)}</blockquote>)
      continue
    }
    const first = itemRE.exec(l)
    if (first) {
      const ordered = /\d/.test(first[2]), at = first[1].length
      const items: string[][] = []
      let inner = 0
      for (; i < src.length; i++) {
        const m = itemRE.exec(src[i])
        if (m && m[1].length < at + 2 && !ruleRE.test(src[i])) {
          if (/\d/.test(m[2]) !== ordered || m[1].length < at) break
          inner = m[1].length + m[2].length + Math.min(m[3].length, 4)
          items.push([m[4]])
        } else if (!src[i].trim()) {
          // It goes on after an empty line when what follows is another item, or further in.
          const next = src.slice(i).find((x) => x.trim())
          if (!next || (indent(next) < at + 2 && !itemRE.test(next))) break
          items[items.length - 1].push('')
        } else if (indent(src[i]) > at) items[items.length - 1].push(src[i].slice(Math.min(inner, indent(src[i]))))
        else break
      }
      const lis = items.map((x, k) => <li key={k} class={/^\[[ xX]\]\s/.test(x[0]) ? 'task' : undefined}>{item(x)}</li>)
      out.push(ordered ? <ol start={Number.parseInt(first[2])}>{lis}</ol> : <ul>{lis}</ul>)
      continue
    }
    const body: string[] = [l]
    for (i++; i < src.length && src[i].trim() && !/^(#{1,6}\s|>|\s*(```|~~~|\|))/.test(src[i]) && !itemRE.test(src[i]) && !/^\s*(=+|-{2,})\s*$/.test(src[i]); i++) body.push(src[i])
    const under = /^\s*(=+|-{2,})\s*$/.exec(src[i] ?? '') // a title with a line under it
    if (under && body.length === 1) { title(under[1][0] === '=' ? 1 : 2, l.trim()); i++; continue }
    out.push(<p>{lines(body)}</p>)
  }
  return out
}

export function Markdown({ text }: { text: string }) {
  return <div class="md">{blocks(text.split('\n'))}</div>
}

// A Markdown file, laid out as a page. What stands before the text (front matter) is shown apart, comments aren't.
export function Doc({ text }: { text: string }) {
  const [, about, rest] = /^---\r?\n([\s\S]*?)\r?\n---\r?\n([\s\S]*)$/.exec(text) ?? [, '', text]
  return (
    <div class="doc-page selectable">
      {about && <pre class="doc-about">{about}</pre>}
      <Markdown text={rest!.replace(/\r/g, '').replace(/<!--[\s\S]*?-->/g, '')} />
    </div>
  )
}
