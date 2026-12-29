import { resultText } from './powerEvents'
import { Button, TextField } from '@radix-ui/themes'
import { useRef, useState, type FormEvent } from 'react'
import { jsonBody, jsonRequest, RequestFailure, requestMessage } from './api'
import { powerLabel, type useTelemetry } from './telemetry'
import { WindowsWarning } from './SSHFields'
import EditDialog from './EditDialog'
import { shutdownEndpoint, type SSHSettings } from './operations'

type Result = { kind: 'shutdown_completed' | 'shutdown_failed' | 'shutdown_uncertain'; detail: string }
type Props = {
  name: string; ssh: SSHSettings; router?: boolean; revision: string; close: () => void
  telemetry: ReturnType<typeof useTelemetry>; ups: string; upsName: string
}

export default function ShutdownTest({ name, ssh, router, revision, close, telemetry, ups, upsName }: Props) {
  const [busy, setBusy] = useState(false)
  const [result, setResult] = useState<Result>()
  const [error, setError] = useState('')
  const pending = useRef(false)
  const { connection, snapshot } = telemetry
  const reading = connection === 'connected' && snapshot?.source === 'nut' && snapshot.quality === 'fresh'
    ? snapshot.devices.find(d => d.id === ups && !d.remote && !d.quality) : undefined
  const flags = reading?.flags?.split(/\s+/) ?? []
  const online = reading?.state === 'online' && flags.includes('OL') && flags.every(flag => flag === 'OL' || flag === 'CHRG')

  const blocked = flags.some(flag => flag === 'BOOST' || flag === 'TRIM')
    ? 'The UPS is correcting the utility voltage. Wait for the voltage to stabilize before testing.'
    : flags.includes('RB') ? 'The UPS reports that its battery needs replacing. Resolve the warning before testing.'
    : flags.includes('OL') ? 'Wait for utility power with no other UPS warnings or activity except charging.'
    : 'Wait for a current utility power reading before testing.'

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!online || pending.current || result) return
    const form = event.currentTarget
    const password = new FormData(form).get('password')
    form.reset()
    if (!password) return
    pending.current = true
    setBusy(true)
    setError('')
    const fallback = 'Couldn’t confirm shutdown. No reply from the shutdown test.'
    // A router can drop the browser connection without closing it cleanly.
    const controller = new AbortController()
    const timeout = window.setTimeout(() => controller.abort(), 22000)
    try {
      const reply = await jsonRequest<Result>(shutdownEndpoint + '-test', fallback, {
        ...jsonBody({ name, revision, password }), signal: controller.signal,
      })
      if (!['shutdown_completed', 'shutdown_failed', 'shutdown_uncertain'].includes(reply?.kind) || typeof reply.detail !== 'string' || !reply.detail.trim()) throw new Error(fallback)
      setResult(reply)
    } catch (cause) {
      const message = requestMessage(cause, fallback)
      if (cause instanceof RequestFailure && cause.status === 401) {
        setError(message)
      } else {
        const status = cause instanceof RequestFailure ? cause.status : undefined
        const refused = status && ((status >= 400 && status < 500 && status !== 408) || (status === 503 && message.includes('Nothing was sent')))
        setResult(refused ? { kind: 'shutdown_failed', detail: message === fallback ? 'PowerAcorn declined the shutdown test.' : message }
          : { kind: 'shutdown_uncertain', detail: fallback })
      }
    } finally {
      clearTimeout(timeout)
      pending.current = false
      setBusy(false)
    }
  }

  const completed = result?.kind === 'shutdown_completed'
  const address = ssh.ip.includes(':') ? '[' + ssh.ip + ']' : ssh.ip
  return <EditDialog title={result ? 'Shutdown test for ' + name : 'Shut down ' + name + ' now?'} close={close} busy={busy}
    confirmation={result ? 'Automatic shutdown settings are unchanged.' : 'This test sends the real shutdown command now, even if automatic shutdown is off.'}>
    <div className="live-plan shutdown-test">
      <strong>{ssh.user}@{address}:{ssh.port}</strong>
      <code>{ssh.shutdown}</code>
    </div>
    {result ? <div role={completed ? 'status' : 'alert'} className={completed ? 'ssh-saved' : 'caution'}>
      <strong>{resultText(result.detail)}</strong>
      {completed && <p>Check {name} to confirm it powered off.</p>}
      {result.kind === 'shutdown_uncertain' && <p>Check {name} directly. PowerAcorn won’t retry this test.</p>}
    </div> : !online && !busy ? <p role="alert" className="caution">
      {upsName} · {reading ? powerLabel(reading) : 'Readings unavailable'}. {blocked}
    </p> : <>
      <WindowsWarning command={ssh.shutdown} />
      <p className="caution">{router && <strong>Shutting down {name} may disconnect this page and other devices. </strong>}
        Save your work and make sure you can turn {name} back on.</p>
      <form className="name-editor" onSubmit={submit}>
        <label htmlFor="shutdown-test-password">Administrator password</label>
        <TextField.Root id="shutdown-test-password" type="password" required maxLength={256} name="password"
          autoComplete="current-password" disabled={busy} />
        {error && <p role="alert" className="feedback-error">{error}</p>}
        <Button type="submit" className="action destructive" disabled={busy}>{busy ? 'Sending shutdown command…' : 'Shut down now'}</Button>
      </form>
    </>}
  </EditDialog>
}
