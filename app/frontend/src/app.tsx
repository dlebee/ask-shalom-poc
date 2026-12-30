import { useEffect, useState } from 'preact/hooks'
import { Backend, EV, on } from './api'
import type { AgentView, AppInfo, Settings, VoiceState } from './api'
import { Empty } from './screens/Empty'
import { SettingsScreen } from './screens/Settings'
import { MainScreen } from './screens/Main'
import { CreateAgent } from './screens/CreateAgent'
import { Voice } from './screens/Composer'
import { Terminals } from './screens/Terminals'
import { follow } from './livecall'

export type Route = 'empty' | 'targets' | 'voice' | 'integrations' | 'main'

// A start route can come from the URL (ASKSHALOM_START), e.g. "?theme=dark#/settings/voice".
function routeFromHash(): { route?: Route; create?: boolean } {
  const h = location.hash.replace(/^#\/?/, '')
  switch (h) {
    case 'settings/targets': return { route: 'targets' }
    case 'settings/integrations': return { route: 'integrations' }
    case 'settings/voice': return { route: 'voice' }
    case 'main': return { route: 'main' }
    case 'create': return { route: 'main', create: true }
  }
  return {}
}

function useTheme(pref: string | undefined) {
  const forced = new URLSearchParams(location.search).get('theme')
  const [systemDark, setSystemDark] = useState(matchMedia('(prefers-color-scheme: dark)').matches)
  useEffect(() => {
    const mq = matchMedia('(prefers-color-scheme: dark)')
    const f = () => setSystemDark(mq.matches)
    mq.addEventListener('change', f)
    return () => mq.removeEventListener('change', f)
  }, [])
  const p = forced || pref || 'system'
  const theme = p === 'system' ? (systemDark ? 'dark' : 'light') : p
  useEffect(() => { document.documentElement.dataset.theme = theme }, [theme])
  return theme
}

export function App() {
  const [info, setInfo] = useState<AppInfo | null>(null)
  const [route, setRoute] = useState<Route>('empty')
  const [createOpen, setCreateOpen] = useState(false)
  const [agents, setAgents] = useState<AgentView[]>([])
  const [voice, setVoice] = useState<VoiceState>({ mode: '', phase: '', to: null, ring: 0, on: false, muted: false })
  useTheme(info?.settings.theme)

  useEffect(() => {
    Backend.Info().then((i) => {
      setInfo(i)
      const start = routeFromHash()
      setRoute(start.route ?? (i.firstRun ? 'empty' : 'main'))
      if (start.create) setCreateOpen(true)
    })
    Backend.Agents().then((a) => setAgents(a ?? []))
    const offs = [
      on<AgentView[]>(EV.Agents, (a) => setAgents(a ?? [])),
      on<VoiceState>(EV.Voice, (v) => { follow(v); setVoice(v) }),
    ]
    return () => offs.forEach((f) => f())
  }, [])

  if (!info) return <div class="window" />

  const updateSettings = (s: Settings) => setInfo({ ...info, settings: s, firstRun: s.targets?.length ? false : true })
  const refreshInfo = () => Backend.Info().then(setInfo)

  const done = () => {
    Backend.Agents().then((a) => {
      setAgents(a ?? [])
      if (!info.settings.targets?.length) return setRoute('empty')
      setRoute('main')
      if (!a?.length) setCreateOpen(true)
    })
  }

  return (
    <Voice.Provider value={voice}>
    <div class="window">
      {route === 'empty' && <Empty mode={info.mode} onSetup={() => setRoute('targets')} />}
      {(route === 'targets' || route === 'voice' || route === 'integrations') && (
        <SettingsScreen
          page={route}
          info={info}
          onPage={setRoute}
          onSettings={(s) => { updateSettings(s); refreshInfo() }}
          onDone={done}
        />
      )}
      {route === 'main' && (
        <MainScreen
          info={info}
          agents={agents}
          onSettings={() => setRoute('targets')}
          onChanged={updateSettings}
          onNewAgent={() => setCreateOpen(true)}
        />
      )}
      <Terminals />
      {createOpen && (
        <CreateAgent
          onClose={() => setCreateOpen(false)}
          onCreated={() => { setCreateOpen(false); Backend.Agents().then((a) => setAgents(a ?? [])) }}
        />
      )}
    </div>
    </Voice.Provider>
  )
}
