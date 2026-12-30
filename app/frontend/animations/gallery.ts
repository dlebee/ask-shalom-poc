import * as THREE from 'three'
// @ts-expect-error robot and modelled are opened up by build.mjs
import { Space, robot, modelled, type Area, type Bot, type Spot } from '../src/space'
import type { Kind } from '../src/doing'
import { ideas } from './ideas'

const TEAL = '#2F7F73', PINK = '#B0487A', VIOLET = '#6B5AA8', BLUE = '#3E7CB1'
const $ = <T extends HTMLElement>(q: string, of: ParentNode = document) => of.querySelector<T>(q)!
const esc = (s: string) => s.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`)

type Item = { id: string; name: string; when: string; moves: string; kind?: Kind; color?: string; near?: boolean; bare?: boolean; scene?: string; fixed?: boolean; none?: boolean; idea?: string }
const parts: { title: string; text: string; items: Item[] }[] = [
  { title: 'Your ideas, to try', text: 'These aren’t in the app yet. Compare them with what is there now, just below.', items: [
    { id: 'idea-boxes', name: 'Checkboxes filling', when: 'Running tests, in place of the four lamps', moves: 'Three boxes fill and get their tick, one after the other. 4 seconds. Not the real test progress either.', kind: 'test', color: BLUE, idea: 'boxes' },
    { id: 'idea-bulb', name: 'Light bulb', when: 'Thinking, in place of the three dots', moves: 'It flickers, then lights up with rays. 3 seconds.', kind: 'think', color: VIOLET, idea: 'bulb' },
    { id: 'idea-face', name: 'Thinking face', when: 'Thinking, in place of the three dots', moves: 'It tilts its head, its eyes wander and a brow goes up. A hand is at its chin.', kind: 'think', color: TEAL, idea: 'face' },
  ] },
  { title: 'What a session is doing', text: 'A sign floats over the robot while it works. It follows the last tool the session used.', items: [
    { id: 'write', name: 'Lines filling up', when: 'Writing or editing a file', moves: 'Three lines grow one after the other, then start over. 5 seconds.', kind: 'write', color: TEAL },
    { id: 'read', name: 'Magnifying glass', when: 'Reading files, searching the code', moves: 'It drifts in a flat figure of eight. 4.5 seconds.', kind: 'read', color: PINK },
    { id: 'run', name: 'Gear', when: 'Any command: building, installing, working on a server', moves: 'It turns steadily. 4 seconds a turn.', kind: 'run', color: VIOLET },
    { id: 'test', name: 'Four lamps', when: 'Running tests', moves: 'Four cubes light up in turn, then go dark. 2.5 seconds. It isn’t the real test progress.', kind: 'test', color: BLUE },
    { id: 'push', name: 'Parcel taking off', when: 'Committing, pushing, working on GitHub', moves: 'A parcel rises, turns and shrinks. 2 seconds.', kind: 'push', color: TEAL },
    { id: 'web', name: 'Globe', when: 'Searching the web, reading a page, using a browser', moves: 'It turns. 8 seconds a turn.', kind: 'web', color: PINK },
    { id: 'think', name: 'Three dots', when: 'Thinking, planning, working with helpers', moves: 'The dots hop one after the other. 2 seconds.', kind: 'think', color: VIOLET },
  ] },
  { title: 'How the robot stands', text: 'Its body and eyes tell the state from afar, also without the sign.', items: [
    { id: 'body', name: 'Working', when: 'Under every sign above', moves: 'Both arms type, the head turns a little, the light on its chest beats. Blue eyes.', kind: 'think', color: BLUE, bare: true },
    { id: 'wait', name: 'Needs you', when: 'It asks for your OK or an answer', moves: 'It waves one big arm, and a gold exclamation mark bounces. Gold eyes.', kind: 'wait', color: TEAL },
    { id: 'idle', name: 'Ready', when: 'Its turn is over', moves: 'It looks slowly left and right. Nothing above it. Green eyes.', kind: 'idle', color: PINK },
    { id: 'asleep', name: 'Asleep', when: 'Its program isn’t running', moves: 'Grey, head down, eyes shut. It breathes, barely.', kind: 'asleep', color: VIOLET },
    { id: 'failed', name: 'Failed', when: 'It stopped with an error', moves: 'The head hangs to one side under a still red cross. Red eyes.', kind: 'failed', color: BLUE },
    { id: 'blink', name: 'Blink and float', when: 'Always, unless it sleeps', moves: 'The eyes close for a moment every 4.3 seconds. The body bobs up and down.', kind: 'idle', color: TEAL, near: true },
  ] },
  { title: 'Between robots', text: 'What shows that sessions belong together.', items: [
    { id: 'drone', name: 'Drones', when: 'Sub-agents at work, six at most', moves: 'Small robots with a rotor sway over their session. They come and go without a transition.', scene: 'drone' },
    { id: 'arc', name: 'Dotted arc', when: 'A session waits for another one', moves: 'Blue dots run from the one that waits to the one it waits for.', scene: 'arc' },
    { id: 'fork', name: 'Fork line', when: 'A session was forked from another', moves: 'The line itself is still. The fork stands beside its parent, a bit smaller.', scene: 'fork', fixed: true },
  ] },
  { title: 'The camera and the panels', text: 'What moves when you do something.', items: [
    { id: 'lean', name: 'Coming closer, going back', when: 'Click a robot, then click beside it', moves: 'The view glides in fast, then slows. Clicking beside it returns to where you were.', scene: 'lean', fixed: true },
    { id: 'ring', name: 'Ring of options', when: 'Click a robot', moves: 'The ring grows from 80% and fades in. 0.14 seconds.', scene: 'ring', fixed: true },
    { id: 'panel', name: 'Side panel', when: 'Double click a robot, or ask Shalom', moves: 'It slides in a little from the right while fading in. 0.18 seconds. It closes at once.', scene: 'panel', fixed: true },
  ] },
  { title: 'What has no animation today', text: 'These just switch from one moment to the next. Pick the ones you want to see move.', items: [
    { id: 'finish', name: 'A session finishes', when: 'Working becomes ready', moves: 'The sign vanishes and the eyes turn green. Easy to miss.', none: true },
    { id: 'change', name: 'It turns to something else', when: 'From reading to testing, for example', moves: 'One sign is replaced by the next.', none: true },
    { id: 'come', name: 'A session comes or goes', when: 'Started, archived, or done for now', moves: 'The robot is there or gone, and the others jump to their new places.', none: true },
    { id: 'sent', name: 'A message reaches it', when: 'You or Shalom send it something', moves: 'Nothing shows it, until it starts working.', none: true },
    { id: 'owner', name: 'It changes hands', when: 'Take over, or give back to Claude', moves: 'Only the small mark in its label changes.', none: true },
    { id: 'all', name: 'Show all', when: 'The button under the view', moves: 'The view jumps out, without a glide.', none: true },
  ] },
]
const items = parts.flatMap((p) => p.items)

// ---- your choices ----
type Choice = { do: string; speed: number; note: string }
const KEY = 'ask-shalom-animations'
let mine: Record<string, Choice> = {}
try { mine = JSON.parse(localStorage.getItem(KEY) ?? '{}') } catch { /* then without */ }
const plain = (x: Item) => (x.none ? 'leave' : x.idea ? 'open' : 'keep')
const of = (x: Item): Choice => (mine[x.id] ??= { do: plain(x), speed: 1, note: '' })
const touched = (x: Item) => { const c = of(x); return c.do !== plain(x) || c.speed !== 1 || !!c.note.trim() }
const inWords = () => {
  const l = items.filter(touched).map((x) => {
    const c = of(x)
    return `- ${x.name} (${x.when.toLowerCase()}): ${{ add: 'add an animation', use: 'use this idea', no: 'not this idea', open: 'undecided' }[c.do] ?? c.do}${c.speed !== 1 ? `, ${c.speed}x speed` : ''}${c.note.trim() ? `. ${c.note.trim()}` : ''}`
  })
  return l.length ? `My choices for the 3D animations. Keep the rest as it is.\n${l.join('\n')}` : 'Keep all 3D animations as they are.'
}

$('#parts').innerHTML = parts.map((p) => `<section><h2>${p.title}</h2><p>${p.text}</p><div class="grid">${p.items.map((x) => {
  const c = of(x), ways = x.idea ? [['use', 'Use it'], ['change', 'Change'], ['no', 'Not this']] : x.none ? [['leave', 'Leave'], ['add', 'Animate it']] : [['keep', 'Keep'], ['change', 'Change'], ['remove', 'Remove']]
  return `<article id="x-${x.id}" class="${x.none ? 'none' : ''}">
    ${x.none ? '' : `<div class="pic" data-scene="${x.scene ?? ''}">${x.kind ? '<canvas role="img"></canvas>' : ''}</div>`}
    <h3>${x.name}</h3><p class="when">${x.when}</p><p>${x.moves}</p>
    <div class="ways" role="radiogroup" aria-label="${x.name}">${ways.map(([k, t]) => `<label><input type="radio" id="${x.id}-${k}" name="${x.id}" value="${k}"${c.do === k ? ' checked' : ''}><span>${t}</span></label>`).join('')}</div>
    ${x.none || x.fixed ? '' : `<label class="speed">Speed <input id="${x.id}-speed" type="range" min="0.25" max="3" step="0.25" value="${c.speed}"><output>${c.speed}×</output></label>`}
    <input class="note" id="${x.id}-note" maxlength="300" placeholder="What should it do instead?" aria-label="Your idea for: ${x.name}" value="${esc(c.note)}">
  </article>` }).join('')}</div></section>`).join('')

const count = () => { const n = items.filter(touched).length; $('#count').textContent = n ? `${n} ${n === 1 ? 'choice' : 'choices'} to tell Claude` : 'Nothing changed yet' }
const mark = (x: Item) => { const a = $(`#x-${x.id}`), c = of(x); a.dataset.do = c.do; a.classList.toggle('says', !['remove', 'no', plain(x)].includes(c.do) || !!c.note) }
items.forEach(mark)
count()
$('#parts').addEventListener('input', (e) => {
  const i = e.target as HTMLInputElement, x = items.find((x) => `x-${x.id}` === i.closest('article')?.id)
  if (!x) return
  const c = of(x)
  if (i.type === 'radio') c.do = i.value
  else if (i.type === 'range') { c.speed = Number(i.value); $('output', i.parentElement!).textContent = `${c.speed}×` }
  else c.note = i.value
  if (i.type === 'radio') mark(x)
  count()
  try { localStorage.setItem(KEY, JSON.stringify(mine)) } catch { /* then it is forgotten */ }
})
$('#copy').addEventListener('click', async () => {
  const t = $<HTMLTextAreaElement>('#words')
  t.value = inWords()
  try { await navigator.clipboard.writeText(t.value); $('#copy').textContent = 'Copied. Paste it to Claude' } catch { t.hidden = false; t.focus(); t.select() }
  setTimeout(() => { $('#copy').textContent = 'Copy my choices' }, 2500)
})

// ---- moving ----
let on = !matchMedia('(prefers-reduced-motion: reduce)').matches
const playing = () => { $('#play').textContent = on ? 'Pause all' : 'Play all'; document.body.classList.toggle('still', !on) }
$('#play').addEventListener('click', () => { on = !on; playing() })
playing()
const seen = new Set<Element>()
const watch = new IntersectionObserver((es) => es.forEach((e) => (e.isIntersecting ? seen.add(e.target) : seen.delete(e.target))), { rootMargin: '80px' })

type Open = { draw: (t: number) => void; look: { enableZoom: boolean } }
// The app's own view in a box of the page. It runs on the page's clock.
function view(host: HTMLElement, place: (s: Spot[]) => void, speed = () => 1) {
  const s = new Space(host, place), inner = s as unknown as Open, draw = inner.draw.bind(s)
  let t = 3, was = performance.now()
  inner.draw = () => { const now = performance.now(); if (on) t += Math.min(0.1, (now - was) / 1000) * speed(); was = now; if (seen.has(host)) draw(t) }
  inner.look.enableZoom = false // the wheel scrolls the page
  watch.observe(host)
  return s
}
const bot = (key: string, color: string, kind: Kind, more: Partial<Bot> = {}): Bot => ({ key, color, kind, forks: [], helpers: [], ...more })
const flat = (key: string, name: string, color: string, bots: Bot[]): Area => ({ key, name, color, flat: true, folders: [{ key, name, bots }] })

function stage() {
  const host = $('#stage'), names = $('#names'), ring = $('#ring')
  const says: Record<string, string> = { a: 'Writing', b: 'Running tests', c: 'Needs you', d: 'Pushing', e: 'Waits for “Running tests”', f: 'Asleep', g: 'Searching the web', h: 'Fork, reading', i: 'Failed', j: 'Ready' }
  names.innerHTML = Object.entries(says).map(([k, t]) => `<span data-k="${k}">${t}</span>`).join('')
  let near = ''
  const s = view(host, (spots) => {
    for (const p of spots) {
      const el = names.querySelector<HTMLElement>(`[data-k="${p.key}"]`)
      if (el) { el.style.transform = `translate(${p.x}px,${p.y}px) translateX(-50%)`; el.style.opacity = p.room < 60 || near ? '0' : '1' }
      if (p.key === near) ring.style.transform = `translate(${(p.body.l + p.body.r) / 2}px,${(p.body.t + p.body.b) / 2}px)`
    }
  })
  s.show([
    flat('web', 'storefront', TEAL, [bot('a', TEAL, 'write', { helpers: ['a1', 'a2'], forks: [bot('h', TEAL, 'read')] }), bot('b', TEAL, 'test')]),
    flat('api', 'payments', PINK, [bot('c', PINK, 'wait'), bot('e', PINK, 'idle'), bot('d', PINK, 'push')]),
    flat('ops', 'servers', VIOLET, [bot('g', VIOLET, 'web'), bot('i', VIOLET, 'failed'), bot('f', VIOLET, 'asleep'), bot('j', VIOLET, 'idle')]),
  ], [['e', 'b']])
  const back = () => { if (!near) return; near = ''; ring.hidden = true; s.leave() }
  const go = (k: string) => { near = k; ring.hidden = true; void ring.offsetWidth; ring.hidden = false; s.lean(k) }
  host.addEventListener('click', (e) => { const k = s.at(e.clientX, e.clientY); if (says[k] && k !== near) go(k); else back() })
  $('#s-near').addEventListener('click', () => go('c'))
  $('#s-back').addEventListener('click', back)
  $('#s-turn').addEventListener('click', () => { back(); s.step({ turn: 0.4 }) })
  $('#s-in').addEventListener('click', () => { back(); s.step({ nearer: 0.7 }) })
  $('#s-out').addEventListener('click', () => { back(); s.step({ nearer: 1.4 }) })
  $('#s-all').addEventListener('click', () => { near = ''; ring.hidden = true; s.reset() })
}

function small(x: Item, host: HTMLElement) {
  const speed = () => of(x).speed
  if (x.scene === 'ring' || x.scene === 'panel') {
    host.innerHTML = x.scene === 'ring' ? '<div class="ring small"></div>' : '<div class="mini"><i></i><i></i><i></i></div>'
    const el = host.firstElementChild as HTMLElement
    if (x.scene === 'ring') el.innerHTML = $('#ring').innerHTML
    setInterval(() => { if (!on) return; el.hidden = true; setTimeout(() => { el.hidden = false }, 500) }, 2600)
    return
  }
  const s = view(host, () => {}, speed)
  if (x.scene === 'drone') s.show([flat('p', 'storefront', TEAL, [bot('a', TEAL, 'think', { helpers: ['1', '2', '3', '4'] })])])
  if (x.scene === 'fork') s.show([flat('p', 'payments', PINK, [bot('a', PINK, 'write', { forks: [bot('b', PINK, 'read')] })])])
  if (x.scene === 'arc') s.show([flat('p', 'tests', VIOLET, [bot('a', VIOLET, 'idle')]), flat('q', 'fix', BLUE, [bot('b', BLUE, 'write')])], [['a', 'b']])
  if (x.scene === 'lean') {
    s.show([flat('p', 'servers', BLUE, [bot('a', BLUE, 'wait'), bot('b', BLUE, 'run'), bot('c', BLUE, 'asleep'), bot('d', BLUE, 'idle')])])
    let close = false
    setInterval(() => { if (!on || !seen.has(host)) return; close = !close; if (close) s.lean('a'); else s.leave() }, 2400)
  }
}

function tiles() {
  const r = new THREE.WebGLRenderer({ antialias: true, alpha: true })
  r.shadowMap.enabled = true
  r.shadowMap.type = THREE.PCFSoftShadowMap
  const camera = new THREE.PerspectiveCamera(30, 1, 0.1, 50)
  const all = items.filter((x) => x.kind).map((x, i) => {
    const canvas = $<HTMLCanvasElement>(`#x-${x.id} canvas`), scene = new THREE.Scene(), b = robot(x.kind, x.color, i)
    canvas.setAttribute('aria-label', `${x.name}: ${x.moves}`)
    const sun = new THREE.DirectionalLight(0xfff2d8, 2.2)
    sun.position.set(3, 7, 5)
    sun.castShadow = true
    sun.shadow.mapSize.set(1024, 1024)
    const floor = new THREE.Mesh(new THREE.CylinderGeometry(1.5, 1.5, 0.16, 64), new THREE.MeshStandardMaterial({ color: new THREE.Color(x.color).lerp(new THREE.Color(0xfaf7f0), 0.62), roughness: 0.65 }))
    floor.position.y = -0.08
    floor.receiveShadow = true
    if (x.bare || x.idea) b.o.children[1].visible = false
    const idea = x.idea ? ideas[x.idea]() : null
    if (idea) { idea.o.position.y = 2.42; b.o.add(idea.o) }
    scene.add(new THREE.HemisphereLight(0xffffff, 0x8a7a5a, 1.7), sun, floor, b.o)
    watch.observe(canvas)
    return { x, canvas, scene, move: (t: number) => { b.move(t); idea?.move(t) }, t: 0 }
  })
  let was = 0
  const tick = (now: number) => {
    requestAnimationFrame(tick)
    if (now - was < 31) return
    const dt = Math.min(0.1, (now - was) / 1000)
    was = now
    for (const a of all) {
      if (on) a.t += dt * of(a.x).speed
      if (!seen.has(a.canvas)) continue
      const k = Math.min(2, devicePixelRatio), w = Math.round(a.canvas.clientWidth * k), h = Math.round(a.canvas.clientHeight * k)
      if (!w || !h) continue
      if (a.canvas.width !== w || a.canvas.height !== h) { a.canvas.width = w; a.canvas.height = h }
      const size = r.getSize(new THREE.Vector2())
      if (size.x !== w || size.y !== h) r.setSize(w, h, false)
      camera.aspect = w / h
      camera.updateProjectionMatrix()
      if (a.x.near) { camera.position.set(0.5, 1.9, 4.4); camera.lookAt(0, 1.25, 0) } else { camera.position.set(1.6, 3, 8.2); camera.lookAt(0, 1.3, 0) }
      a.move(a.t)
      r.render(a.scene, camera)
      const g = a.canvas.getContext('2d')!
      g.clearRect(0, 0, w, h)
      g.drawImage(r.domElement, 0, 0)
    }
  }
  requestAnimationFrame(tick)
}

void (modelled as Promise<void>).then(() => {
  stage()
  tiles()
  items.filter((x) => x.scene).forEach((x) => small(x, $(`#x-${x.id} .pic`)))
}).catch((e: Error) => { $('#names').textContent = `The 3D view can’t be shown here: ${e.message}` })
