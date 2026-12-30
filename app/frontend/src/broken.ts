// An error in here can leave the window half drawn, with buttons that do nothing. Then it says so, and offers to load
// again. This is without Preact, that may be what broke. The last one is kept in localStorage, under last.error.
const own = (e: unknown) => (e instanceof TypeError || e instanceof ReferenceError || e instanceof RangeError) && !/load failed|failed to fetch/i.test(e.message)

function say(e: unknown) {
  const text = e instanceof Error ? `${e.name}: ${e.message}` : String(e)
  localStorage.setItem('last.error', JSON.stringify({ at: new Date().toISOString(), text, stack: e instanceof Error ? e.stack?.slice(0, 3000) : '' }))
  if (document.querySelector('.broken')) return
  const bar = document.createElement('div'), what = document.createElement('span'), again = document.createElement('button'), away = document.createElement('button')
  bar.className = 'broken'
  bar.setAttribute('role', 'alert')
  what.textContent = `Something broke in this window, so parts of it may not work. (${text.slice(0, 160)})`
  again.textContent = 'Load again'
  again.className = 'btn btn-hi'
  again.onclick = () => location.reload()
  away.textContent = '×'
  away.className = 'icon-btn'
  away.setAttribute('aria-label', 'Close')
  away.onclick = () => bar.remove()
  bar.append(what, again, away)
  document.body.append(bar)
}

export function watchErrors() {
  addEventListener('error', (e) => { if (e.error) say(e.error) }) // without one: "ResizeObserver loop…", harmless
  addEventListener('unhandledrejection', (e) => { if (own(e.reason)) say(e.reason) }) // Preact's own come this way
}
