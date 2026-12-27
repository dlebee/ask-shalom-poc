import { Brand, Logo, SlidersIcon } from '../icons'
import { ModeBadge } from './common'

export function Empty({ mode, onSetup }: { mode: string; onSetup: () => void }) {
  return (
    <>
      <header class="topbar">
        <div class="topbar-left"><Brand /><ModeBadge mode={mode} /></div>
        <button class="link-btn" onClick={onSetup}><SlidersIcon />Settings</button>
      </header>
      <main class="center">
        <div class="empty">
          <Logo size={96} label="Shalom" />
          <h1>Shalom. You have no targets yet.</h1>
          <p>A target is a cluster where your agents will run. Ask Shalom uses the access you already have on this Mac, and keeps nothing anywhere else.</p>
          <button class="btn btn-primary btn-lg" onClick={onSetup}>Set up a target</button>
        </div>
      </main>
    </>
  )
}
