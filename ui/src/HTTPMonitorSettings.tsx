import RefreshButton from './RefreshButton'
import { Button, Spinner, TextField } from '@radix-ui/themes'
import { Toggle } from './Fields'
import Confirmation from './Confirmation'
import { useEffect, useState, type FormEvent } from 'react'
import EditDialog from './EditDialog'
import { jsonBody, jsonRequest, requestMessage } from './api'

const endpoint = '/api/v1/system/http-monitor'
const statusLabels = {
  off: 'Off', listening: 'Listening', waiting: 'Waiting for the server IP',
  'port-in-use': 'Port 80 is in use', invalid: 'Saved setting is invalid', unavailable: 'Could not start',
}
type Status = { address: string; state: keyof typeof statusLabels; revision: number }

export default function HTTPMonitorSettings({ blocked }: { blocked?: boolean }) {
  const [current, setCurrent] = useState<Status>()
  const [reload, setReload] = useState(0)
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState('')
  const [editing, setEditing] = useState(false)
  const [enabled, setEnabled] = useState(false)
  const [address, setAddress] = useState('')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')

  useEffect(() => {
    const request = new AbortController()
    const fallback = 'Could not load HTTP monitor status.'
    void jsonRequest<Status>(endpoint, fallback, { signal: request.signal })
      .then(value => { if (!request.signal.aborted) { setCurrent(value); setLoadError('') } })
      .catch(cause => { if (!request.signal.aborted) setLoadError(requestMessage(cause, fallback)) })
      .finally(() => { if (!request.signal.aborted) setLoading(false) })
    return () => request.abort()
  }, [reload])

  function open() {
    if (!current) return
    setEnabled(Boolean(current.address))
    setAddress(current.address || window.location.hostname)
    setError('')
    setMessage('')
    setEditing(true)
  }

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!current || saving) return
    if (enabled && !address.trim()) {
      setError('Enter the server’s private or Tailscale IPv4 address.')
      return
    }
    const fallback = 'Could not save HTTP monitor settings.'
    setSaving(true)
    setError('')
    try {
      const next = await jsonRequest<Status>(endpoint, fallback,
        jsonBody({ address: enabled ? address.trim() : '', revision: current.revision }))
      setCurrent(next)
      setEditing(false)
      setMessage(!next.address ? 'HTTP monitor disabled.' :
        next.state === 'listening' && !blocked ? 'HTTP monitor enabled.' : 'HTTP monitor settings saved.')
    } catch (cause) {
      setError(requestMessage(cause, fallback))
    } finally {
      setSaving(false)
    }
  }

  return <section className="notice ups-setup operation-panel" aria-labelledby="http-monitor-title">
    <h2 id="http-monitor-title">HTTP monitor</h2>
    <p>HTTP shows unencrypted, read-only UPS data. Sign-in and settings require HTTPS.</p>
    {current && <dl className="wizard-summary">
      <dt>Status</dt><dd>{blocked && current.address ? 'Blocked by monitor access' : statusLabels[current.state]}</dd>
      {current.address && <><dt>Address</dt><dd>{current.state === 'listening' && blocked === false ?
        <a href={`http://${current.address}/`} target="_blank" rel="noreferrer">http://{current.address}/</a> : current.address}</dd></>}
    </dl>}
    {loading && <p role="status"><Spinner aria-hidden="true" />Checking HTTP monitor status…</p>}
    {loadError && <p className="feedback-error" role="alert">{loadError}</p>}
    {current?.state === 'port-in-use' && !blocked && <p role="alert" className="caution">
      Another service uses port 80. Keep using HTTPS or select a different private address on this server. Check which service needs the port before changing it.
    </p>}
    {message && <Confirmation>{message}</Confirmation>}
    <div className="http-monitor-actions">
      <Button type="button" className="action" disabled={loading || !current || Boolean(loadError)} onClick={open}>Configure HTTP monitor</Button>
      <RefreshButton disabled={loading} onClick={() => {
        setLoading(true)
        setMessage('')
        setReload(value => value + 1)
      }}>Refresh status</RefreshButton>
    </div>
    {editing && <EditDialog title="Configure HTTP monitor" busy={saving} close={() => setEditing(false)}>
      <form className="name-editor" onSubmit={event => void save(event)}>
        <label className="import-device">
          <Toggle checked={enabled} onCheckedChange={checked => setEnabled(checked)} />
          Enable read-only HTTP monitor
        </label>
        {enabled && <>
          <label htmlFor="http-monitor-address">Server IPv4 address</label>
          <TextField.Root id="http-monitor-address" value={address} onChange={event => setAddress(event.currentTarget.value)}
            autoComplete="off" inputMode="decimal" maxLength={15} required aria-describedby="http-monitor-address-help" />
          <small id="http-monitor-address-help">Enter a LAN address assigned to this server, such as 192.168.1.20. If Tailscale runs on the server, you can use its Tailscale IPv4 address.</small>
          <p className="caution">{blocked ? 'The HTTP monitor will serve readings only if you allow guest access again.' :
            'Anyone who can reach this address on TCP port 80 can view the readings when guest access is allowed. HTTP traffic is unencrypted.'}</p>
        </>}
        {error && <p className="feedback-error" role="alert">{error}</p>}
        <Button type="submit" className="action" disabled={saving}>{saving ? 'Saving…' : 'Save HTTP monitor settings'}</Button>
      </form>
    </EditDialog>}
  </section>
}
