// Colors for shell commands. It only cuts the text in pieces: together they are always exactly the text.
import type { ComponentChildren } from 'preact'

const words = new Set('if then else elif fi for while until do done case esac in function select time'.split(' '))
// Comment, heredoc, strings, variable, operator, blank, word.
const partRE = /(#[^\n]*)|(<<-?\s*(['"]?)([A-Za-z_]\w*)\3[^\n]*\n[\s\S]*?(?:\n[ \t]*\4(?=\n|$)|$))|('[^']*(?:'|$)|"(?:\\[\s\S]|[^"\\])*(?:"|$))|(\$(?:\w+|\{[^}]*\}|[@*#?$!-]))|(\d*[<>]+&?\d*|\$\(|&&|\|\|?|;;?|[&(){}])|(\\\n|\s+)|((?:\\[^\n]|[^\s'"$<>|&;(){}\\])+|[\s\S])/y

export function Shell({ text }: { text: string }): ComponentChildren {
  const out: ComponentChildren[] = []
  let first = true // the next word is a command
  let glued = false // it goes on from the piece before, so # isn't a comment and - isn't an option
  partRE.lastIndex = 0
  for (let m = partRE.exec(text); m && m[0]; m = partRE.exec(text)) {
    let t = m[0], c = ''
    if (m[1] !== undefined && glued) { // $x#y
      t = '#'
      partRE.lastIndex = m.index + 1
    } else if (m[1] !== undefined) c = 'note'
    else if (m[2] !== undefined || m[5] !== undefined) c = 'str'
    else if (m[6] !== undefined) c = 'var'
    else if (m[7] !== undefined) c = 'op'
    else if (m[9] !== undefined) {
      if (words.has(t) && first) c = 'op'
      else if (/^\w+=/.test(t) && first) c = 'var'
      else if (first && !glued) c = 'cmd'
      else if (t[0] === '-' && !glued) c = 'opt'
    }
    if (m[8] !== undefined) { if (t.includes('\n') && t[0] !== '\\') first = true }
    else if (c === 'op') first = !/[<>]/.test(t) && !/^(for|case|select|in|function)$/.test(t)
    else if (c !== 'note' && c !== 'var') first = false
    glued = m[8] === undefined && c !== 'op'
    out.push(c ? <span class={`sh-${c}`}>{t}</span> : t)
  }
  return out
}
