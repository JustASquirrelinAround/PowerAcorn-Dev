import { Timestamp } from './DateTime'
import { Button, TextField } from '@radix-ui/themes'
import { useEffect, useState, type FormEvent } from 'react'
import { jsonBody, jsonRequest, requestMessage } from './api'
import Help from './Help'

type TokenStatus = { active: boolean; expires?: string; token?: string }
const endpoint = '/api/v1/integration-token'
const statusFailure = 'Could not check the API token. Select Retry token status.'
const updateFailure = 'Could not confirm the token change. Reopen Sharing and access to check its status before trying again.'

export default function Integrations() {
  const [status, setStatus] = useState<TokenStatus>()
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [saving, setSaving] = useState(false)
  const [retry, setRetry] = useState(0)
  useEffect(() => {
    const request = new AbortController()
    void jsonRequest<TokenStatus>(endpoint, statusFailure, { signal: request.signal })
      .then(value => { if (!request.signal.aborted) setStatus(value) })
      .catch(failure => { if (!request.signal.aborted) setError(requestMessage(failure, statusFailure)) })
    return () => request.abort()
  }, [retry])

  async function update(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (saving) return
    const form = event.currentTarget
    const action = (event.nativeEvent as SubmitEvent).submitter?.getAttribute('value') ?? 'rotate'
    const password = new FormData(form).get('password')
    form.reset()
    setSaving(true)
    setError('')
    setNotice('')
    try {
      const result = await jsonRequest<TokenStatus>(endpoint, updateFailure, jsonBody({ action, password }))
      setStatus(result)
      setNotice(result.active ? 'New API token created. Copy it before leaving this page.' : 'API token revoked. Clients using it can no longer read UPS data.')
    } catch (failure) {
      setError(requestMessage(failure, updateFailure))
    } finally {
      setSaving(false)
    }
  }

  return <>
    <section className="notice ups-setup operation-panel api-sharing">
      <h2>Read-only UPS API</h2>
      <p>Create a token only if another app needs UPS readings. It grants read-only access for 90 days. Keep it private.</p>
      <dl className="wizard-summary">
        <dt>Token status</dt><dd>{status?.active && status.expires ? <>Active until <Timestamp value={status.expires} kind="date" /></> :
          status ? 'No active token' : error ? 'Unavailable' : 'Checking…'}</dd>
      </dl>
      <Help title="Connect a monitoring tool">
        <p>Use your PowerAcorn HTTPS address and verify its certificate as you would in the browser. Send the token in the request’s <code>Authorization</code> header.</p>
        <dl className="wizard-summary">
          <dt>JSON snapshot</dt><dd><code translate="no">GET /api/v1/integrations/snapshot</code></dd>
          <dt>Prometheus metrics</dt><dd><code translate="no">GET /metrics</code></dd>
          <dt>Authorization header value</dt><dd><code translate="no">Bearer &lt;token&gt;</code></dd>
        </dl>
      </Help>
      {error && <p role="alert" className="feedback-error">{error}</p>}
      {error && !status && <Button variant="ghost" className="text-action" type="button" onClick={() => {
        setError('')
        setRetry(value => value + 1)
      }}>Retry token status</Button>}
      {notice && <p role="status" className="save-notice">{notice}</p>}
      {status?.token && <div className="name-editor operation-restore">
        <label htmlFor="integration-issued-token">API token</label>
        <TextField.Root id="integration-issued-token" readOnly value={status.token} aria-describedby="issued-token-help"
          spellCheck={false} autoComplete="off" translate="no" />
        <small id="issued-token-help">Copy it now and store it securely. PowerAcorn shows it only when it is created.</small>
      </div>}
      {status && <Help key={String(status.active)} title={status.active ? 'Manage API token' : 'Set up API access'} disabled={saving} lazy>
        <form className="name-editor" onSubmit={event => void update(event)}>
          <label htmlFor="integration-password">Administrator password</label>
          <TextField.Root type="password" id="integration-password" name="password" required maxLength={256} autoComplete="current-password"
            aria-describedby="integration-password-help" />
          <small id="integration-password-help">{status.active ?
            'PowerAcorn accepts one token. Replacing or revoking it immediately stops access for tools using the old token.' :
            'Confirm your PowerAcorn password to give another app access to readings.'}</small>
          <Button type="submit" className="action" value="rotate" disabled={saving}>{status.active ? 'Replace API token' : 'Create API token'}</Button>
          {status.active && <Button type="submit" className="action destructive" value="revoke" disabled={saving}>Revoke API token</Button>}
          {saving && <p role="status">Updating the API token…</p>}
        </form>
      </Help>}
    </section>
  </>
}
