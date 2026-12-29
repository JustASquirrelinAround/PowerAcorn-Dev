import { Button, TextField } from '@radix-ui/themes'
import { useState, type FormEvent } from 'react'
import { jsonBody, jsonRequest, requestMessage } from './api'
import EditDialog from './EditDialog'
import { Choice, Option } from './Fields'

export const periods = [1, 7, 30]
export const periodLabel = (days: number) => days === 1 ? '24 hours' : days + ' days'

export default function SampleRetention({ current, close, saved }: {
  current: number; close: () => void; saved: (days: number) => void
}) {
  const [days, setDays] = useState(current)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const reducing = days < current
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy || current === days) return
    const form = event.currentTarget
    const password = new FormData(form).get('password') ?? undefined
    form.reset()
    setBusy(true)
    setError('')
    const failure = 'Could not confirm the change. Select Refresh to check the saved setting.'
    try {
      const result = await jsonRequest<{ retentionDays: number }>('/api/v1/history/retention', failure,
        jsonBody({ previous: current, days, password }))
      if (result.retentionDays !== days) throw new Error()
      saved(days)
    } catch (cause) {
      setError(requestMessage(cause, failure))
    } finally { setBusy(false) }
  }
  return <EditDialog title="Reading history" close={close} busy={busy}>
    <p>PowerAcorn keeps the last 24 hours of readings, including extra samples during outages. Longer periods add one reading per hour for every UPS, starting with the next sample.</p>
    <form className="name-editor" onSubmit={submit}>
      <label htmlFor="retention-days">Keep readings for</label>
      <Choice id="retention-days" value={String(days)} disabled={busy} onValueChange={value => { setDays(Number(value)); setError('') }}>
        {periods.map(n => <Option key={n} value={String(n)}>{periodLabel(n)}</Option>)}
      </Choice>
      <small>Power events and outage reports have separate limits.</small>
      {reducing && <>
        <p className="caution">This removes older hourly readings for all UPS devices during the next recording cycle. Export any readings you need first. This cannot be undone.</p>
        <label htmlFor="retention-password">Administrator password</label>
        <TextField.Root type="password" id="retention-password" name="password" autoComplete="current-password" required maxLength={256} />
      </>}
      {error && <p role="alert" className="feedback-error">{error}</p>}
      <Button className={reducing ? 'action destructive' : 'action'} disabled={busy || current === days} type="submit">
        {busy ? 'Saving…' : reducing ? 'Shorten reading history' : 'Save reading history'}
      </Button>
    </form>
  </EditDialog>
}
