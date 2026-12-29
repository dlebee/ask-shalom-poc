// The slider for how long ago a session may have been used to be shown, in the menu and in 3D alike.
import { useState } from 'preact/hooks'

const stops = [1, 2, 4, 8, 12, 24, 48, 72, 168, Infinity] // hours
const store = 'menu.hours'

// The words go after "used in": nothing for all of them.
const words = (h: number) => h === Infinity ? '' : `the last ${h === 1 ? 'hour' : h < 48 ? `${h} hours` : `${h / 24} days`}`

export function useLately() {
  const [at, setAt] = useState(() => {
    const had = localStorage.getItem(store), i = had === null ? -1 : stops.indexOf(Number(had))
    return i < 0 ? stops.indexOf(4) : i
  })
  const hours = stops[at]
  return { at, hours, words: words(hours), set: (i: number) => { setAt(i); localStorage.setItem(store, String(stops[i])) } }
}

export function LatelySlider({ of }: { of: ReturnType<typeof useLately> }) {
  const says = of.words ? of.words.replace(/^the l/, 'L') : 'All sessions'
  return (
    <label class="lately" title={of.words ? `Sessions at work or used in ${of.words}. All the way right shows all` : 'All sessions, however long ago they were used'}>
      <span>{says}</span>
      <input type="range" min={0} max={stops.length - 1} step={1} value={of.at} aria-label="Show sessions by time" aria-valuetext={says}
        style={{ '--done': `${(of.at / (stops.length - 1)) * 100}%` }} onInput={(e) => of.set(Number(e.currentTarget.value))} />
    </label>
  )
}
