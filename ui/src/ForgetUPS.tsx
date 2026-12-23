import { Button, TextField } from '@radix-ui/themes'
import { useState, type FormEvent } from 'react'
import { jsonBody, jsonRequest, requestMessage } from './api'
import EditDialog from './EditDialog'
import type { InventoryDevice } from './NUTImport'

export default function ForgetUPS({ device, name, close, removed }: {
  device: InventoryDevice; name: string; close: () => void; removed: (records: InventoryDevice[]) => void
}) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  async function forget(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy) return
    const form = event.currentTarget
    const password = new FormData(form).get('password')
    form.reset()
    const fallback = 'Could not confirm the change. Check UPS devices before trying again.'
    setBusy(true)
    setError('')
    try {
      removed(await jsonRequest<InventoryDevice[]>('/api/v1/ups-inventory', fallback, jsonBody({ device, password })))
    } catch (cause) {
      setError(requestMessage(cause, fallback))
      setBusy(false)
    }
  }
  return <EditDialog title="Remove saved UPS" confirmation="Remove the saved hardware details from inventory." close={close} busy={busy}>
    <p><strong>{name}</strong> · <code>{device.id}</code></p>
    <p>{[device.manufacturer, device.model, device.driver].filter(Boolean).join(' · ')}</p>
    <p>NUT continues monitoring this UPS. Live readings, names, policies, battery records and history stay in place.</p>
    <form className="name-editor" method="post" onSubmit={event => void forget(event)}>
      <label htmlFor="forget-password">Administrator password</label>
      <TextField.Root id="forget-password" name="password" type="password" autoComplete="current-password" required maxLength={256} />
      {error && <p role="alert" className="feedback-error">{error}</p>}
      <Button type="submit" disabled={busy} className="action destructive">{busy ? 'Removing…' : 'Remove from inventory'}</Button>
    </form>
  </EditDialog>
}
