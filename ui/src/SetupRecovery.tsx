import { Button, TextField } from '@radix-ui/themes'
import { useEffect, useState, type FormEvent } from 'react'
import { jsonRequest, requestMessage } from './api'
import EditDialog from './EditDialog'

export type ConfigurationStatus = {
  configuration?: 'matching' | 'untracked' | 'changed' | 'unknown'
  changedFiles?: string[]
  setup?: string
  changePending?: 'usb-add' | 'usb-remove' | 'usb-tune'
  resetPending?: boolean
  nativePending?: boolean
  monitor?: string
  supply?: string
  logins?: number
}

export function pendingSetup(health?: ConfigurationStatus) {
  if (health?.resetPending) return 'The UPS reset didn’t finish.'
  if (health?.changePending) return 'A change to your USB devices didn’t finish.'
  if (health?.setup === 'interrupted') return 'USB setup didn’t finish.'
  return ''
}

export function ConfigurationWarning({ health }: { health?: ConfigurationStatus }) {
  if (health?.nativePending) return <p className="caution" role="status">Server protection setup did not finish. Open Shutdown → This server and select Turn on server protection to resume verification.</p>
  if (health?.configuration === 'unknown') {
    return <p role="status" className="caution">PowerAcorn could not verify the managed NUT files. Check the host’s file permissions and setup backup.</p>
  }
  if (health?.configuration !== 'changed') return null
  return <p role="status" className="caution">NUT settings changed after USB setup
    {' '}(<code translate="no">{health.changedFiles?.join(', ')}</code>). Review these files in the host’s NUT configuration directory.
    Start over is unavailable while the files differ.</p>
}

type SetupStatus = {
  ready: boolean
  additional?: string[]; identifier?: string
  issue?: string
  message?: string
  health?: ConfigurationStatus & { setup: string }
}

const endpoint = '/api/v1/ups-setup/recover'
const checkFailure = 'Could not check for interrupted setup. Reopen UPS setup to try again.'
const recoverFailure = 'Could not confirm the recovery result. Reopen UPS setup to check the current status.'

export default function SetupRecovery({ onRecovered, onFilesChanged, onStatus }: {
  onStatus: (health?: ConfigurationStatus) => void
  onRecovered: (completed: boolean, message: string, reverted: boolean) => void
  onFilesChanged: (changed: boolean) => void
}) {
  const [additional, setAdditional] = useState<string[]>([])
  const [identifier, setIdentifier] = useState('')
  const [health, setHealth] = useState<ConfigurationStatus>()
  const [checkFailed, setCheckFailed] = useState(false)
  const [blocked, setBlocked] = useState(false)
  const [review, setReview] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    const request = new AbortController()
    void jsonRequest<SetupStatus>(endpoint, checkFailure, { signal: request.signal }).then(result => {
      if (request.signal.aborted) return
      setHealth(result.health)
      onStatus(result.health)
      setAdditional(result.additional ?? [])
      onFilesChanged(result.health?.configuration === 'changed' || result.health?.configuration === 'unknown')
      if (result.health?.setup === 'unknown') setBlocked(true)
      if (result.health?.setup === 'interrupted' && result.identifier) setIdentifier(result.identifier)
    }).catch(() => { if (!request.signal.aborted) setCheckFailed(true) })
    return () => request.abort()
  }, [onFilesChanged, onStatus])

  async function recover(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy || !identifier) return
    const form = event.currentTarget
    const password = String(new FormData(form).get('password') ?? '')
    form.reset()
    setBusy(true)
    setError('')
    try {
      const body = new URLSearchParams({ identifier, password })
      for (const id of additional) body.append('identifier', id)
      const result = await jsonRequest<SetupStatus>(endpoint, recoverFailure, { method: 'POST', body })
      if (!result.ready || (result.issue !== 'setup-completed' && result.issue !== 'setup-restored' && result.issue !== 'addition-reverted')) {
        setError(result.message || recoverFailure)
        return
      }
      setIdentifier('')
      onStatus(undefined)
      setReview(false)
      onRecovered(result.issue !== 'setup-restored', result.message ?? 'Setup recovery finished.', result.issue === 'addition-reverted')
    } catch (failure) {
      setError(requestMessage(failure, recoverFailure))
    } finally {
      setBusy(false)
    }
  }

  if (blocked) return <p className="caution">PowerAcorn could not verify its setup journal. Check the setup service and its backup directory on the host.</p>
  if (checkFailed) return <p className="caution" role="status">{checkFailure}</p>
  if (!identifier) return <ConfigurationWarning health={health} />
  return <section className="notice ups-setup">
    <h2>{health?.changePending ? 'USB change was interrupted' : health?.resetPending ? 'Start over was interrupted' : 'Previous setup was interrupted'}</h2>
    <p>{health?.changePending ? 'Review the previous configuration for' : health?.resetPending ? 'Review the interrupted reset for' : 'Recover the setup for'} <code translate="no">{[identifier, ...additional].join(', ')}</code> before trying again.</p>
    <Button type="button" className="action" onClick={() => { setError(''); setReview(true) }}>Review recovery</Button>
    {review && <EditDialog title="Recover interrupted setup" confirmation="Review the recovery steps before changing NUT settings." busy={busy} close={() => setReview(false)}>
      {additional.length > 0 && <p>Recovery applies to all listed UPS devices together.</p>}
      {health?.changePending ? <p>PowerAcorn will check whether the {health.changePending === 'usb-add' ? 'addition' : health.changePending === 'usb-tune' ? 'driver change' : 'removal'} was saved. It can start or stop the affected driver and reload the local NUT server. Keep all USB cables connected until every reading is verified.{health.changePending === 'usb-add' && ' If the new driver fails to start, PowerAcorn can restore the previous device list after checking the other UPS devices.'}</p> :
      <p>{health?.resetPending && 'If monitoring has stopped, recovery finishes Start over. If monitoring is still running, recovery may restart missing services. '}PowerAcorn checks the saved setup and current NUT services. It keeps a running setup with verified readings, or restores the original NUT files if the relevant services are inactive.</p>}
      <form className="name-editor" onSubmit={event => void recover(event)}>
        <label htmlFor="recovery-password">Administrator password</label>
        <TextField.Root id="recovery-password" name="password" type="password" autoComplete="current-password" required maxLength={256} />
        {error && <p role="alert" className="feedback-error">{error}</p>}
        <Button type="submit" className="action" disabled={busy}>{busy ? 'Checking setup…' : 'Recover setup'}</Button>
      </form>
    </EditDialog>}
  </section>
}
