import { Button, TextField } from '@radix-ui/themes'
import { useState, type FormEvent } from 'react'
import { toast } from 'sonner'
import { jsonBody, jsonRequest, requestMessage } from './api'
import { Timestamp } from './DateTime'
import EditDialog from './EditDialog'
import { Check, Toggle } from './Fields'
import Help from './Help'
import { displayName, type UPSNames } from './telemetry'

export type Recovery = {
  ups: string
  enabled: boolean
  waitMinutes: number
  graceMinutes: number
  phase: 'idle' | 'waiting' | 'scheduled' | 'requested' | 'failed'
  due?: string
  reason?: string
}

export function RecoveryStatus({ value, available }: { value: Recovery; available: boolean }) {
  if (value.phase === 'requested') return <>NUT shutdown requested. Check the UPS and devices after restart.</>
  if (value.phase === 'failed') return <span className="caution">{value.reason}</span>
  if (!available) return <>Recovery unavailable. Check server protection and the UPS connection.</>
  if (value.phase === 'scheduled' && value.due) return <>NUT shutdown scheduled for <Timestamp value={value.due} />. Turn off automatic power recovery to cancel.</>
  if (value.phase === 'waiting') return <>Waiting for stable utility power before restarting the UPS output.</>
  return <>Automatic power recovery is on.</>
}

const minutes = (n: number) => n === 1 ? '1 minute' : n + ' minutes'

export default function PowerRecovery({ supply, names, value, changed }: {
  supply?: string; names: UPSNames; value: Recovery; changed: (state: Recovery) => void
}) {
  const [open, setOpen] = useState(false)
  const [confirmed, setConfirmed] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const { enabled } = value
  const id = enabled ? value.ups : supply
  if (!id) return null
  const label = displayName(id, names)
  const wait = value.ups === id ? value.waitMinutes : 5
  const grace = value.ups === id ? value.graceMinutes : 5
  const pending = value.phase === 'scheduled' || value.phase === 'waiting'
  function edit() {
    setConfirmed(false)
    setError('')
    setOpen(true)
  }
  async function save(event?: FormEvent<HTMLFormElement>) {
    event?.preventDefault()
    if (busy) return
    const data = event && new FormData(event.currentTarget)
    const fallback = 'Could not confirm the change. Refresh to check the saved setting.'
    setBusy(true)
    setError('')
    try {
      const result = await jsonRequest<Recovery>('/api/v1/power-recovery', fallback, jsonBody({
        ups: id, enabled: !!data, confirmed: !!data && confirmed,
        waitMinutes: data ? Number(data.get('wait')) : wait,
        graceMinutes: data ? Number(data.get('grace')) : grace,
        password: data?.get('password') ?? '',
      }))
      if (result.ups !== id || result.enabled !== !!data) throw new Error(fallback)
      changed(result)
      setOpen(false)
      toast.success(result.enabled ? 'Automatic power recovery saved.' : 'Automatic power recovery turned off.')
    } catch (cause) { setError(requestMessage(cause, fallback)) }
    finally { setBusy(false) }
  }
  return <section className="notice ups-setup ups-wizard power-recovery" aria-labelledby="power-recovery-title">
    <div className="action-row">
      <h2 id="power-recovery-title">Automatic power recovery</h2>
      <label>{enabled ? 'On' : 'Off'} <Toggle aria-label="Automatic power recovery" checked={enabled}
        disabled={busy || value.phase === 'requested'} onCheckedChange={on => on ? edit() : void save()} /></label>
    </div>
    <p>If utility power returns after devices shut down, NUT can shut down this server and cycle all outlets on <strong>{label}</strong> to restart the equipment.</p>
    {enabled && <>
      <p role="status"><RecoveryStatus value={value} available={supply === id} /></p>
      <p>Wait for {minutes(wait)} of stable power and allow {minutes(grace)} for devices to shut down. Both timers must finish.</p>
      {!pending && supply === id && value.phase !== 'requested' &&
        <Button type="button" className="secondary-action" onClick={edit}>Edit wait times</Button>}
    </>}
    {error && !open && <p className="feedback-error" role="alert">{error}</p>}
    <Help title="When will the outlets restart?">
      <p>All devices with automatic SSH shutdown on this UPS must accept their commands. A test shutdown never starts recovery. If a device misses its trigger, check it and restart it manually.</p>
      <p>Any interruption restarts the stable power wait. Low battery takes priority. NUT can shut down this server at any time to protect it.</p>
      <p>Choose recovery events in Alerts to get email updates. A router that’s already off can prevent delivery.</p>
    </Help>
    {open && <EditDialog title={enabled ? 'Edit wait times' : 'Turn on automatic power recovery'} busy={busy} close={() => setOpen(false)}
      confirmation={<>During recovery, NUT shuts down this server and can interrupt power to everything connected to <strong>{label}</strong>, including equipment still running.</>}>
      <form className="name-editor" onSubmit={event => void save(event)}>
        <label htmlFor="return-wait">Wait after utility power returns (minutes)</label>
        <TextField.Root id="return-wait" name="wait" type="number" min={1} max={60} required defaultValue={wait} />
        <small>Choose 1 to 60 minutes. A new outage restarts this wait.</small>
        <Help title="Advanced timing">
          <label htmlFor="return-grace">Time for devices to shut down (minutes)</label>
          <TextField.Root id="return-grace" name="grace" type="number" min={1} max={60} required defaultValue={grace} />
          <small>Allow 1 to 60 minutes from the last accepted SSH shutdown command. This can overlap the wait for stable power.</small>
        </Help>
        <p>Some UPS models stay off or skip the cycle if power is already back. Only enable this after checking your equipment.</p>
        <label className="import-device"><Check checked={confirmed} onCheckedChange={setConfirmed} required />
          I’ve verified that this UPS cycles its outlets with utility power on, this server restarts, and all connected equipment can safely lose power.</label>
        <label htmlFor="return-password">Administrator password</label>
        <TextField.Root id="return-password" name="password" type="password" autoComplete="current-password" required maxLength={256} />
        {error && <p role="alert" className="feedback-error">{error}</p>}
        <Button type="submit" disabled={!confirmed || busy}>{busy ? 'Saving…' : enabled ? 'Save wait times' : 'Turn on recovery'}</Button>
      </form>
    </EditDialog>}
  </section>
}
