import { Button, TextField } from '@radix-ui/themes'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { jsonRequest, requestMessage } from './api'

type ResetResult = { ready: boolean; additional?: string[]; identifier?: string; message?: string; issue?: string }

const endpoint = '/api/v1/ups-setup/reset'
const checkFailure = 'Could not check whether you can start over. Return to UPS setup and reopen this review.'
const resetFailure = 'Could not confirm whether the restore finished. Return to UPS setup and check the current configuration before retrying.'

export default function ResetSetup({ onCancel, onReset, only, onBusy }: { only?: string; onBusy?: (busy: boolean) => void; onCancel: () => void; onReset: (message: string) => void }) {
  const [additional, setAdditional] = useState<string[]>([])
  const [identifier, setIdentifier] = useState('')
  const [password, setPassword] = useState('')
  const [saving, setSaving] = useState(false)
  const [message, setMessage] = useState('Checking whether the first USB setup can be restored…')
  const [error, setError] = useState(false)
  const heading = useRef<HTMLHeadingElement>(null)

  useEffect(() => {
    heading.current?.focus()
    const request = new AbortController()
    void (async () => {
      try {
        const result = await jsonRequest<ResetResult>(endpoint, checkFailure, { signal: request.signal })
        if (request.signal.aborted) return
        if (result.ready && result.identifier) {
          if (only && (result.identifier !== only || result.additional?.length)) {
            setError(true)
            setMessage('The list of USB devices changed. Close this window and review the list again.')
            return
          }
          setIdentifier(result.identifier)
          setAdditional(result.additional ?? [])
          setMessage('')
        } else {
          setError(true)
          setMessage(result.message || 'Start over is unavailable for this UPS. Return to UPS setup to review your options.')
        }
      } catch (failure) {
        if (!request.signal.aborted) {
          setError(true)
          setMessage(requestMessage(failure, checkFailure))
        }
      }
    })()
    return () => request.abort()
  }, [only])

  async function reset(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (saving || !identifier) return
    onBusy?.(true)
    setSaving(true)
    setError(false)
    setMessage('Restoring the original NUT configuration…')
    const body = new URLSearchParams({ identifier, password })
    for (const id of additional) body.append('identifier', id)
    setPassword('')
    try {
      const result = await jsonRequest<ResetResult>(endpoint, resetFailure, { method: 'POST', body })
      if (result.ready) onReset(result.message || 'Original NUT settings restored. Set up your USB UPS again.')
      else {
        setError(true)
        setMessage(result.message || resetFailure)
        if (result.issue === 'rollback') setIdentifier('')
      }
    } catch (failure) {
      setError(true)
      setMessage(requestMessage(failure, resetFailure))
    } finally {
      onBusy?.(false)
      setSaving(false)
    }
  }

  return <section className="notice ups-setup ups-wizard" aria-labelledby="start-over-heading">
    <h2 id="start-over-heading" ref={heading} tabIndex={-1}>Start over with UPS setup</h2>
    {message && <p className={error ? 'feedback-error' : undefined} role={error ? 'alert' : 'status'}>{message}</p>}
    {identifier && <>
      <dl className="wizard-summary"><dt>UPS to remove</dt>{[identifier, ...additional].map(id => <dd key={id}><code>{id}</code></dd>)}</dl>
      <p className="caution">PowerAcorn will save a backup, stop monitoring {additional.length ? `all ${additional.length + 1} UPS devices listed here` : 'this UPS'}, and restore the NUT configuration from before setup.</p>
      <p>Run USB setup again to resume monitoring. PowerAcorn will assign a new NUT identifier to each device. Update any clients that use the old identifiers.</p>
      <form className="name-editor" onSubmit={event => void reset(event)}>
        <label htmlFor="reset-password">Administrator password</label>
        <TextField.Root id="reset-password" name="password" type="password" autoComplete="current-password" maxLength={256} required
          aria-describedby="reset-password-help" value={password} disabled={saving} onChange={event => setPassword(event.currentTarget.value)} />
        <small id="reset-password-help">Enter the password you use to sign in to PowerAcorn to confirm the restore.</small>
        <Button className="action destructive" type="submit" disabled={saving}>{saving ? 'Restoring…' : 'Restore and start over'}</Button>
      </form>
    </>}
    <Button className="action" type="button" disabled={saving} onClick={onCancel}>{only ? 'Cancel' : 'Back to UPS setup'}</Button>
  </section>
}
