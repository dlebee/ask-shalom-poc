// Who has a session of the owner's computer: Claude, or Ask Shalom.
import { Logo, StarIcon } from '../icons'

const says: Record<string, [string, string]> = {
  shalom: ['In Shalom', 'Ask Shalom has it: write to it here'],
  desktop: ['In Claude', 'It is open in Claude Desktop'],
  codex: ['In ChatGPT', 'It is open in ChatGPT, in its app or in a terminal'],
  other: ['Open elsewhere', 'Another program on this Mac has it open'],
  terminal: ['In a terminal', 'It is open in Claude Code in a terminal'],
}

export const ownerWords = (owner = '') => says[owner]?.[0] ?? ''

// OwnerMark is the sign for it, with words where there is room. Nothing for one that nobody has open.
export function OwnerMark({ of, words, size = 13, onClick }: { of?: string; words?: boolean; size?: number; onClick?: (e: MouseEvent) => void }) {
  const it = says[of ?? '']
  if (!it) return null
  return <span class={`owner is-${of}${words ? ' chip' : ''}`} title={it[1]} onClick={onClick}>{of === 'shalom' ? <Logo size={size} label="" /> : <StarIcon size={size} />}{words ? it[0] : <span class="sr-only">{it[0]}</span>}</span>
}
