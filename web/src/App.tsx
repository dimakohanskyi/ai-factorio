import { useEffect, useState } from 'react'
import { LOGGED_OUT, openSession, type Session } from './api'
import Factory from './Factory'
import './style.css'

// The old TUI-style board (Board.tsx, was #board) is off for now: nothing routes to it.
export default function App() {
  const [session, setSession] = useState<Session | null>()
  const [error, setError] = useState('')
  useEffect(() => {
    openSession().then(setSession, (e) => (setError((e as Error).message), setSession(null)))
    // the server has a new token, or the cookie is too old
    const out = () => setSession(null)
    addEventListener(LOGGED_OUT, out)
    return () => removeEventListener(LOGGED_OUT, out)
  }, [])
  if (session === undefined) return <div className="fx" />
  if (session) return <Factory terminal={session.terminal} />
  return <Login error={error} onDone={(s) => (setError(''), setSession(s))} />
}

function Login({ error, onDone }: { error: string; onDone: (s: Session) => void }) {
  const [token, setToken] = useState('')
  const [bad, setBad] = useState(error)
  const [busy, setBusy] = useState(false)
  const submit = async () => {
    setBusy(true)
    setBad('')
    try {
      const s = await openSession(token.trim())
      if (s) return onDone(s)
      setBad('The browser did not keep the login. Allow cookies for this page.')
    } catch (e) {
      setBad((e as Error).message)
    }
    setBusy(false)
  }
  return (
    <div className="fx">
      <form className="login" onSubmit={(e) => (e.preventDefault(), submit())}>
        <h1>ai-factorio</h1>
        <label htmlFor="token">Token</label>
        <input id="token" type="password" autoComplete="current-password" autoFocus value={token} onChange={(e) => setToken(e.target.value)} />
        <p className="dim">It is AI_FACTORIO_WEB_TOKEN of the server, or it is in the link that factory web prints.</p>
        {bad && (
          <p className="bad" role="alert">
            {bad}
          </p>
        )}
        <button className="b go" disabled={busy || !token.trim()}>
          Log in
        </button>
      </form>
    </div>
  )
}
