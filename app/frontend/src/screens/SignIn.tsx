// Signing in to an agent's account: it happens here, on this computer, and the login goes to the
// agent as a secret. Nothing to do inside the agent.
import { useEffect, useState } from 'preact/hooks'
import { Backend, EV, on } from '../api'
import type { AgentView, SignInState } from '../api'
import { errText } from './common'

export function SignInCard({ agent }: { agent: AgentView }) {
  const [st, setSt] = useState<{ phase: string; error?: string }>({ phase: '' })
  const ref = { target: agent.target, namespace: agent.namespace, agent: agent.name, session: '' }

  useEffect(() => on<SignInState>(EV.SignIn, (s) => {
    if (s.target === agent.target && s.namespace === agent.namespace && s.agent === agent.name) setSt({ phase: s.phase, error: s.error })
  }), [agent.target, agent.namespace, agent.name])

  const signedOut = agent.login === 'missing' || agent.login === 'expired'
  if (!signedOut && (st.phase === '' || st.phase === 'done')) return null

  const start = async () => {
    setSt({ phase: 'preparing' })
    try { await Backend.SignIn(ref) } catch (e) { setSt({ phase: 'failed', error: errText(e) }) }
  }
  const busy = ['preparing', 'browser', 'saving'].includes(st.phase)
  const text: Record<string, string> = {
    preparing: `Getting ${agent.programLabel} ready. The first time takes about half a minute.`,
    browser: 'Finish signing in in your browser.',
    saving: `Giving the login to ${agent.name}…`,
    done: `Signed in. ${agent.name} is picking it up.`,
  }
  return (
    <div class="signin" role="status">
      <div>
        <b>{agent.login === 'expired' ? `${agent.name}'s sign-in has expired` : `${agent.name} isn't signed in to ${agent.programLabel}`}</b>
        <span class={st.phase === 'failed' ? 'err' : ''}>
          {st.phase === 'failed' ? `Sign-in didn't work: ${st.error}` : text[st.phase] ?? `You sign in here, once. ${agent.name} gets the login as a secret.`}
        </span>
      </div>
      {busy ? <button class="btn btn-outline" onClick={() => Backend.CancelSignIn()}>Cancel</button>
        : st.phase !== 'done' && <button class="btn btn-dawn" onClick={start}>{st.phase === 'failed' ? 'Try again' : 'Sign in'}</button>}
    </div>
  )
}
