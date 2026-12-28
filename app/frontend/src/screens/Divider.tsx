// A line between two panels to drag. Double-click puts it back; the arrow keys move it too. Sizes are
// kept on this device.
import { useRef, useState } from 'preact/hooks'

export function useSize(name: string, start: number, min: number, max: number) {
  const clamp = (n: number) => Math.min(max, Math.max(min, n))
  const [size, setSize] = useState(() => {
    const n = Number(localStorage.getItem(`size.${name}`))
    return n ? clamp(n) : start
  })
  const set = (n: number) => { const v = clamp(n); setSize(v); localStorage.setItem(`size.${name}`, String(v)) }
  return { size, set, min, max, reset: () => { setSize(start); localStorage.removeItem(`size.${name}`) } }
}

// at turns the pointer's place into the size: from the left edge of the row and its width.
export function Divider({ label, of, step, at }: {
  label: string; of: ReturnType<typeof useSize>; step: number; at: (x: number, row: DOMRect) => number
}) {
  const [on, setOn] = useState(false)
  const down = useRef(false) // moves can come before the next render
  const end = () => { down.current = false; setOn(false) }
  return (
    <div class={`resizer${on ? ' on' : ''}`} role="separator" aria-orientation="vertical" aria-label={label} tabIndex={0}
      aria-valuemin={of.min} aria-valuemax={of.max} aria-valuenow={Math.round(of.size)} title="Drag to resize, double-click to reset"
      onPointerDown={(e) => { e.preventDefault(); e.currentTarget.setPointerCapture(e.pointerId); down.current = true; setOn(true) }}
      onPointerMove={(e) => { if (down.current) of.set(at(e.clientX, e.currentTarget.parentElement!.getBoundingClientRect())) }}
      onPointerUp={end} onPointerCancel={end} onLostPointerCapture={end}
      onDblClick={of.reset}
      onKeyDown={(e) => {
        const d = e.key === 'ArrowLeft' ? -step : e.key === 'ArrowRight' ? step : 0
        if (d) { e.preventDefault(); of.set(of.size + d) }
      }} />
  )
}
