import StepForm from './StepForm'
import { Button, Spinner, TextField } from '@radix-ui/themes'
import { Check } from './Fields'
import { RadioGroup } from 'radix-ui'
import Help from './Help'
import { useEffect, useState, type FormEvent } from 'react'
import { jsonRequest, requestMessage } from './api'
import EditDialog from './EditDialog'
import { displayName, type UPSNames } from './telemetry'

const endpoint = '/api/v1/ups-setup/shutdown'
const unavailable = 'Could not confirm server protection settings. Check Troubleshooting before trying again.'
type Review = { ready: boolean; message: string; devices?: { id: string; label: string }[] }

export function ShutdownHelp() {
  return <Help title="Turning off server protection">
    <p>Turning off the native monitor removes automatic host protection. During planned maintenance on utility power, remove NUT sharing and have the Linux administrator check for other clients, then retire the local monitor and its startup entry.</p>
    <p>Once the monitor is inactive and disabled at boot, open Shutdown → This server to remove the PowerAcorn rule and account. Custom NUT settings need manual review.</p>
  </Help>
}

export default function SystemShutdown({ names, close, diagnostics }: {
  names: UPSNames; close: () => void; diagnostics: () => void
}) {
  const [review, setReview] = useState<Review>()
  const [confirmation, setConfirmation] = useState(0)
  const [source, setSource] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    const request = new AbortController()
    void jsonRequest<Review>(endpoint, unavailable, { signal: request.signal }).then(result => {
      if (!request.signal.aborted) setReview(result)
    }).catch(reason => { if (!request.signal.aborted) setError(requestMessage(reason, unavailable)) })
    return () => request.abort()
  }, [])

  async function apply(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy || !source) return
    const form = event.currentTarget
    const data = new FormData(form)
    if (!data.has('confirmed') || !data.has('outlets')) return
    const body = new URLSearchParams({ identifier: source, confirm: 'local-primary', password: String(data.get('password')) })

    setConfirmation(value => value + 1)
    setBusy(true)
    setError('')
    try {
      const result = await jsonRequest<Review>(endpoint, unavailable, { method: 'POST', body })
      setReview(result)
    } catch (reason) {
      setError(requestMessage(reason, unavailable))
    } finally {
      setBusy(false)
    }
  }

  return <EditDialog title="Server protection" close={close} busy={busy}>
    {!review && !error && <p role="status"><Spinner aria-hidden="true" />Checking NUT services, settings and utility power…</p>}
    {review && (!review.ready
      ? <p className="setup-failure" role="alert"><strong>Protection unconfirmed</strong>{review.message}</p>
      : review.devices?.length ? null
        : <p className="setup-confirmation" role="status"><strong>Server protection enabled</strong>{review.message}</p>)}
    {review?.ready && review.devices?.length ? <StepForm busy={busy} onSubmit={apply}
      onBack={() => { setConfirmation(value => value + 1); setError('') }}
      steps={[{ title: 'Power source', blocked: !source, fields: <>
      <p>{review.message}</p>
      <fieldset className="host-sources" disabled={busy}>
        <legend id="source-label">UPS powering this host</legend>
        <RadioGroup.Root name="source" aria-labelledby="source-label" required disabled={busy} value={source} onValueChange={setSource}>
        {review.devices.map(({ id, label }) => <label key={id} className="import-device">
          <RadioGroup.Item className="radio" value={id}><RadioGroup.Indicator /></RadioGroup.Item>
          <span>{displayName(id, names)}<small>{label}</small>{names[id] && <small>NUT identifier <code translate="no">{id}</code></small>}</span>
        </label>)}
        </RadioGroup.Root>
      </fieldset>
      <p>Use this setup for a server with one power supply. If another computer controls this UPS or the server has redundant power, use manual setup.</p>
      <ShutdownHelp />
      </> }, { title: 'Confirm shutdown', fields: <div className="step-fields" key={confirmation}>
      <p><strong>{displayName(source, names)}</strong> · Shut down this server on low battery.</p>
      <div className="caution"><strong>Other equipment can lose power</strong>
        <p>After shutdown, the UPS may cut power to every device. Automatic restart depends on each device’s settings.</p>
      </div>
      <p>PowerAcorn backs up settings and enables NUT at boot.</p>
      <label className="import-device"><Check name="confirmed" required />
        I traced the cable. This UPS is the server’s only supply and no other computer controls it.</label>
      <label className="import-device"><Check name="outlets" required />
        All connected equipment can safely lose power, including any NAS or router.</label>
      <small>Allow time for your other devices to shut down before this server loses power.</small>
      <label htmlFor="host-confirm">Administrator password</label>
      <TextField.Root type="password" autoComplete="current-password" id="host-confirm" name="password" required maxLength={256} />
      </div> }]}
      actions={<Button className="action" type="submit" disabled={!source || busy}>{busy ? 'Verifying NUT…' : 'Enable server protection'}</Button>}
    /> : null}
    {error && <p role="alert" className="feedback-error">{error}</p>}
    {(error || (review && !review.ready)) && <Button type="button" className="action" onClick={diagnostics}>Open Troubleshooting</Button>}
  </EditDialog>
}

export function RetireMonitor({ supply, name, close, saved }: {
  supply: string; name: string; close: () => void; saved: (message: string) => void
}) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [confirmed, setConfirmed] = useState(false)
  const failure = 'Could not verify removal. Check NUT and server in Troubleshooting.'
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!confirmed || busy) return
    const form = event.currentTarget
    const password = String(new FormData(form).get('password') ?? '')
    form.reset()
    setConfirmed(false)
    setBusy(true)
    setError('')
    try {
      const result = await jsonRequest<Review>('/api/v1/ups-setup/retire', failure, {
        method: 'POST', body: new URLSearchParams({ identifier: supply, confirm: 'retired-primary', password }),
      })
      if (result.ready) saved(result.message)
      else setError(result.message || failure)
    } catch (cause) { setError(requestMessage(cause, failure)) }
    finally { setBusy(false) }
  }
  return <EditDialog title="Remove inactive shutdown rule" close={close} busy={busy}
    confirmation={<>This removes the local NUT rule and account for <strong>{name}</strong> (<code>{supply}</code>). This server will have no server protection. You can run setup again later.</>}>
    <p>PowerAcorn checks the original backup, utility power and connected clients. It leaves the UPS drivers running and reloads the local NUT server.</p>
    <form className="name-editor" onSubmit={submit}>
      <label className="import-device"><Check checked={confirmed} onCheckedChange={setConfirmed} disabled={busy} />
        I’ve stopped the NUT shutdown monitor on this server and understand the server could lose power without shutting down.</label>
      <label htmlFor="retire-password">Administrator password</label>
      <TextField.Root type="password" id="retire-password" name="password" autoComplete="current-password" maxLength={256} required disabled={busy} />
      {error && <p role="alert" className="feedback-error">{error}</p>}
      <Button disabled={busy || !confirmed} className="action destructive" type="submit">{busy ? 'Checking…' : 'Remove rule and account'}</Button>
    </form>
  </EditDialog>
}
