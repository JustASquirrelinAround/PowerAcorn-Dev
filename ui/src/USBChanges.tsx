import { Button, Spinner, TextField } from '@radix-ui/themes'
import { Choice, Option } from './Fields'
import { useEffect, useState, type FormEvent } from 'react'
import { jsonRequest, requestMessage } from './api'
import ResetSetup from './ResetSetup'
import EditDialog from './EditDialog'
import { displayName, type UPSNames } from './telemetry'

const endpoint = '/api/v1/ups-setup/devices'
const failure = 'Could not verify the USB settings. Check Troubleshooting and reopen this window.'
type Review = { ready: boolean; message: string; identifier?: string; additional?: string[]; devices?: { id: string; label: string }[] }

export default function USBChanges({ names, close, saved, initialRemove = '' }: {
  initialRemove?: string
  names: UPSNames; close: () => void; saved: (message: string, isAddition: boolean) => void
}) {
  const [review, setReview] = useState<Review>()
  const [remove, setRemove] = useState(initialRemove)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const ids = review?.identifier ? [review.identifier, ...review.additional ?? []] : []
  useEffect(() => {
    const request = new AbortController()
    void jsonRequest<Review>(endpoint, failure, { signal: request.signal }).then(result => {
      if (!request.signal.aborted) setReview(result)
    }).catch(reason => { if (!request.signal.aborted) setError(requestMessage(reason, failure)) })
    return () => request.abort()
  }, [])

  async function apply(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy || !review?.ready || !ids.length || (remove && (!ids.includes(remove) || ids.length < 2))) return
    const form = event.currentTarget
    const body = new URLSearchParams({ action: remove ? 'remove' : 'add' })
    for (const id of ids) body.append('identifier', id)
    new FormData(form).forEach((value, key) => body.set(key, String(value)))
    if (remove) {
      body.set('remove', remove)
      form.reset()
    }
    setBusy(true)
    setError('')
    try {
      const result = await jsonRequest<Review>(endpoint, failure, { method: 'POST', body })
      if (result.ready) saved(result.message, !remove)
      else setError(result.message || failure)
    } catch (reason) {
      setError(requestMessage(reason, failure))
    } finally {
      setBusy(false)
    }
  }

  if (initialRemove && review?.ready && ids.length === 1 && ids[0] === initialRemove) {
    return <EditDialog title={`Remove ${displayName(initialRemove, names)}?`} close={close} busy={busy}>
      <ResetSetup only={initialRemove} onCancel={close} onReset={message => saved(message, false)} onBusy={setBusy} />
    </EditDialog>
  }

  return <EditDialog title="Manage USB devices" confirmation={remove && `Remove ${displayName(remove, names)}?`} close={close} busy={busy}>
    {!review && !error && <p role="status"><Spinner aria-hidden="true" />Checking connected devices and utility power…</p>}
    {review && !review.ready && <p role="alert" className="setup-failure">{review.message}</p>}
    {review?.ready && (remove && !ids.includes(remove) ?
      <p role="alert">This UPS isn’t part of the USB setup managed by PowerAcorn. Check its configuration in NUT.</p> : remove ? <form className="name-editor" onSubmit={event => void apply(event)}>
      <p className="caution">This stops the driver for <code>{remove}</code> and removes it from NUT. Keep the USB data cable connected until the change finishes. Past readings and saved inventory remain available.</p>
      <label htmlFor="remove-password">Administrator password</label>
      <TextField.Root type="password" id="remove-password" name="password" autoComplete="current-password" required maxLength={256} />
      <div className="ssh-key-actions">
        <Button type="submit" className="action destructive" disabled={busy}>Remove from NUT</Button>
        <Button variant="ghost" type="button" className="secondary-action" disabled={busy} onClick={initialRemove ? close : () => { setRemove(''); setError('') }}>Cancel</Button>
      </div>
    </form> : <>
      <h3>Configured UPS devices</h3>
      {ids.map(id => <div className="ssh-key-actions" key={id}>
        <span>{displayName(id, names)} {names[id] && <code>{id}</code>}</span>
        {ids.length > 1 && <Button variant="ghost" type="button" className="text-action" disabled={busy} aria-label={`Remove ${displayName(id, names)}`}
          onClick={() => { setRemove(id); setError('') }}>Remove</Button>}
      </div>)}
      {review.devices?.length ? <form className="name-editor" onSubmit={event => void apply(event)}>
        <label htmlFor="new-device">New USB device</label>
        <Choice id="new-device" name="device" required defaultValue={review.devices[0].id}>{review.devices.map(d => <Option key={d.id} value={d.id}>{d.label}</Option>)}</Choice>
        <label htmlFor="new-display">UPS display name (optional)</label>
        <TextField.Root id="new-display" name="name" autoComplete="off" maxLength={64} />
        <p>PowerAcorn will back up the settings, add a driver and verify all readings. Existing NUT identifiers stay the same.</p>
        <Button type="submit" className="action" disabled={busy}>Add USB UPS</Button>
      </form> : <p>{ids.length >= 4 ? 'PowerAcorn manages up to four USB UPS devices. All four are configured.' : 'No additional supported UPS found. Adding another unit with the same USB vendor and product IDs needs manual setup.'}</p>}
    </>)}
    {busy && <p role="status"><Spinner aria-hidden="true" />Updating NUT and checking readings…</p>}
    {error && <p className="feedback-error" role="alert">{error}</p>}
  </EditDialog>
}

export function DriverEditor({ id, name, close, saved }: {
  id: string; name: string; close: () => void; saved: (message: string) => void
}) {
  const [current, setCurrent] = useState<{ name: string; poll: string }>()
  const [poll, setPoll] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    const request = new AbortController()
    void jsonRequest<Review & { drivers?: Record<string, { name: string; poll: string }> }>(endpoint, failure, { signal: request.signal })
      .then(result => {
        if (request.signal.aborted) return
        const driver = result.drivers?.[id]
        if (!result.ready || !driver) {
          setError(result.message || 'This driver is managed outside PowerAcorn. Check the configuration in NUT.')
          return
        }
        setCurrent(driver)
        setPoll(driver.poll)
      }).catch(reason => { if (!request.signal.aborted) setError(requestMessage(reason, failure)) })
    return () => request.abort()
  }, [id])
  async function save() {
    if (!current || busy || current.poll === poll) return
    setBusy(true)
    setError('')
    try {
      const body = new URLSearchParams({ action: 'tune', identifier: id, previous: current.poll, poll })
      const result = await jsonRequest<Review>(endpoint, failure, { method: 'POST', body })
      if (result.ready) saved(result.message)
      else setError(result.message || failure)
    } catch (reason) { setError(requestMessage(reason, failure)) }
    finally { setBusy(false) }
  }
  return <EditDialog title="USB driver settings" close={close} busy={busy}>
    <p>{name}{current && <> · <code>{current.name}</code></>}</p>
    {!current && !error && <p role="status">Checking USB settings and utility power…</p>}
    {current && <div className="name-editor">
      <label>Check the UPS every
        <Choice value={poll || 'default'} disabled={busy} onValueChange={value => setPoll(value === 'default' ? '' : value)}>
          <Option value="default">Driver default</Option>
          {['1', '2', '3', '5'].map(n => <Option key={n} value={n}>{n} second{n !== '1' && 's'}</Option>)}
        </Choice>
      </label>
      <small>Longer intervals reduce USB polling but can delay detection of power changes. Use the default unless your UPS needs a different interval.</small>
      <p>Saving restarts this driver and briefly interrupts readings. Keep the USB cable connected until verification finishes.</p>
      <Button type="button" className="action" disabled={busy || current.poll === poll} onClick={() => void save()}>
        {busy ? 'Verifying readings…' : 'Save and restart driver'}
      </Button>
    </div>}
    {error && <p role="alert" className="feedback-error">{error}</p>}
  </EditDialog>
}
