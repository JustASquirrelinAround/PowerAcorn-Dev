import RefreshButton from './RefreshButton'
import { Button, Spinner } from '@radix-ui/themes'
import Confirmation from './Confirmation'
import { useEffect, useState } from 'react'
import EditDialog from './EditDialog'
import RecordTable from './RecordTable'
import { jsonBody, jsonRequest, requestMessage } from './api'

type Session = { id: string; address?: string; created: string; active: string; current: boolean }
const endpoint = '/api/v1/access/sessions'
import { Timestamp, useDateTime } from './DateTime'

export default function AdministratorSessions() {
  const { format } = useDateTime()
  const [sessions, setSessions] = useState<Session[]>()
  const [reload, setReload] = useState(0)
  const [loadError, setLoadError] = useState('')
  const [selected, setSelected] = useState<Session>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')

  useEffect(() => {
    const request = new AbortController()
    const fallback = 'Could not load administrator sessions.'
    void jsonRequest<Session[]>(endpoint, fallback, { signal: request.signal })
      .then(result => { if (!request.signal.aborted) setSessions(result) })
      .catch(cause => { if (!request.signal.aborted) setLoadError(requestMessage(cause, fallback)) })
    return () => request.abort()
  }, [reload])

  async function signOut(session: Session) {
    const fallback = 'Could not sign out the selected browser. Refresh the list before trying again.'
    setBusy(true)
    setError('')
    try {
      const remaining = await jsonRequest<Session[]>(endpoint, fallback, jsonBody({ id: session.id }))
      setSessions(remaining)
      setSelected(undefined)
      setMessage('The selected browser was signed out.')
    } catch (cause) {
      setError(requestMessage(cause, fallback))
    } finally {
      setBusy(false)
    }
  }

  return <section className="notice ups-setup management session-panel" aria-labelledby="administrator-sessions">
    <h2 id="administrator-sessions">Signed-in browsers</h2>
    <p>You’re signed out after 30 minutes of inactivity or 12 hours in total. Watching live readings doesn’t count as activity.</p>
    {sessions ? <RecordTable heading="administrator-sessions" empty="No active sessions." columns={['Browser', 'Signed in', 'Last activity', 'Action']}
      rows={sessions.map(session => ({
        id: session.id,
        cells: [
          <>{session.current && <>This browser<br /></>}<code translate="no">{session.address ?? 'Unknown address'}</code></>,
          <Timestamp value={session.created} />,
          <Timestamp value={session.active} />,
          session.current ? <form method="post" action="/session/sign-out">
            <Button variant="ghost" type="submit" className="secondary-action">Sign out this browser</Button>
          </form> : <Button variant="ghost" type="button" className="secondary-action"
            aria-label={`Sign out browser at ${session.address ?? 'unknown address'} signed in at ${format(session.created)}`} onClick={() => {
            setSelected(session)
            setError('')
            setMessage('')
          }}>Sign out</Button>,
        ],
      }))} /> : !loadError && <p role="status"><Spinner aria-hidden="true" />Loading signed-in browsers…</p>}
    {message && <Confirmation>{message}</Confirmation>}
    {loadError && <p className="feedback-error" role="alert">{loadError}</p>}
    <RefreshButton disabled={!sessions && !loadError} onClick={() => {
      setSessions(undefined)
      setLoadError('')
      setMessage('')
      setReload(value => value + 1)
    }}>Refresh sessions</RefreshButton>
    {selected && <EditDialog title="Sign out browser" busy={busy} close={() => setSelected(undefined)}
      confirmation={<>The browser at <code translate="no">{selected.address ?? 'an unknown address'}</code> signed in at <Timestamp value={selected.created} />. It will need to sign in again.</>}>
      {error && <p className="feedback-error" role="alert">{error}</p>}
      <Button type="button" className="action" disabled={busy} onClick={() => void signOut(selected)}>
        {busy ? 'Signing out…' : 'Confirm sign-out'}
      </Button>
    </EditDialog>}
  </section>
}
