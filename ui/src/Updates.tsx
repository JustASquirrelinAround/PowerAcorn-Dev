import RefreshButton from './RefreshButton'
import { useCallback, useEffect, useRef, useState } from 'react'
import { Button, TextField } from '@radix-ui/themes'
import { ArrowUpIcon, CheckIcon, CopyIcon } from '@radix-ui/react-icons'
import { jsonBody, jsonRequest, requestMessage } from './api'
import { Timestamp } from './DateTime'
import EditDialog from './EditDialog'
import { Toggle } from './Fields'

const statusPath = '/api/v1/system/update-status'
const releases = 'https://github.com/JustASquirrelinAround/PowerAcorn/releases'
type Release = { tag: string; notes?: string; newer: boolean }
type Status = Partial<Release> & { automatic: boolean; beta: boolean; checkedAt?: string; failed?: boolean }
type Reply = (Release & Partial<Status> & { private?: false }) | { private: true }

export function useUpdates(live: boolean) {
  const [status, setStatus] = useState<Status>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [privateCheck, setPrivateCheck] = useState(false)
  const [dialog, setDialog] = useState<Release>()
  const [message, setMessage] = useState('')
  const serial = useRef(0)

  // Read a local cache. The web service owns the daily GitHub check.
  const refresh = useCallback(async () => {
    if (!live || busy || document.hidden) return
    const request = ++serial.current
    try {
      const next = await jsonRequest<Status>(statusPath, 'Could not read update settings.')
      if (serial.current === request) setStatus(next)
    } catch { /* Keep monitoring available while the service restarts. */ }
  }, [live, busy])
  useEffect(() => {
    if (!live) { setDialog(undefined); setStatus(undefined); return }
    void refresh()
    const timer = window.setInterval(refresh, 5 * 60_000)
    document.addEventListener('visibilitychange', refresh)
    return () => {
      serial.current++
      window.clearInterval(timer)
      document.removeEventListener('visibilitychange', refresh)
    }
  }, [live, refresh])

  async function save(setting: 'automatic' | 'beta', enabled: boolean) {
    if (busy) return
    setBusy(true)
    setError('')
    setMessage('')
    const failure = 'Could not save the update preference.'
    try {
      setStatus(await jsonRequest<Status>(statusPath, failure, jsonBody({ [setting]: enabled })))
      if (setting === 'beta') {
        setDialog(undefined)
        setMessage(enabled ? 'Updates now include beta versions.' : 'Only stable releases will be offered.')
      } else setMessage(enabled ? 'Daily checks turned on.' : 'Daily checks turned off.')
    } catch (reason) { setError(requestMessage(reason, failure)) }
    finally { setBusy(false) }
  }

  async function check(token = '') {
    if (busy) return
    setBusy(true)
    setError('')
    setMessage('')
    const failure = 'Could not check for updates. Try again later.'
    try {
      const next = await jsonRequest<Reply>('/api/v1/system/updates', failure, jsonBody({ token }))
      setPrivateCheck(Boolean(next.private))
      if (!next.private) {
        if (next.automatic !== undefined && next.beta !== undefined) setStatus({ ...next, automatic: next.automatic, beta: next.beta })
        if (next.newer) setDialog(next)
        else setMessage(next.tag ? 'PowerAcorn is up to date.' : 'No stable release is available yet.')
      }
    } catch (reason) { setError(requestMessage(reason, failure)) }
    finally { setBusy(false) }
  }

  const available = live && status?.newer && status.tag
    ? { tag: status.tag, notes: status.notes, newer: true } : undefined
  return { available, status, error, busy, message, privateCheck, check, save, dialog, setDialog, refresh }
}

export type Updates = ReturnType<typeof useUpdates>

export function UpdateBadge({ updates }: { updates: Updates }) {
  if (!updates.available) return null
  return <button type="button" className="update-badge" onClick={() => updates.setDialog(updates.available)}>
    <ArrowUpIcon aria-hidden="true" />Update available
  </button>
}

export function UpdateSettings({ updates }: { updates: Updates }) {
  const { status, busy, error, privateCheck, check, save, message, available } = updates
  return <>
    {status ? <>
      <label className="import-device">
        <Toggle checked={status.automatic} disabled={busy} onCheckedChange={value => void save('automatic', value)}
          aria-labelledby="daily-label" aria-describedby="daily-help" />
        <span><span id="daily-label">Check GitHub for updates every 24 hours</span>
          <small id="daily-help">You choose when to install each update.</small>
        </span>
      </label>
      <label className="import-device">
        <Toggle checked={status.beta} disabled={busy} onCheckedChange={value => void save('beta', value)}
          aria-labelledby="beta-label" aria-describedby="beta-help" />
        <span><span id="beta-label">Include beta versions</span>
          <small id="beta-help">{status.beta
            ? <>Beta versions may have bugs. This setting also applies to <code translate="no">poweracorn -up</code>.</>
            : 'You’ll only get stable releases. Your installed version stays in place.'}</small>
        </span>
      </label>
      {status.checkedAt && <p>{status.failed ? 'Could not reach GitHub at ' : 'Last checked '}<Timestamp value={status.checkedAt} /></p>}
    </> : <RefreshButton onClick={() => void updates.refresh()}>Reload update settings</RefreshButton>}
    <div className="action-row">
      <Button className="secondary-action" disabled={busy} onClick={() => void check()}>Check for updates</Button>
      {available && <Button className="action" onClick={() => updates.setDialog(available)}>View {available.tag}</Button>}
    </div>
    {busy && <p role="status">Please wait…</p>}
    {message && <p role="status">{message}</p>}
    {error && <p role="alert" className="feedback-error">{error}</p>}
    {privateCheck && <form className="name-editor" onSubmit={event => {
      event.preventDefault()
      const form = event.currentTarget
      const token = String(new FormData(form).get('token') ?? '')
      form.reset()
      void check(token)
    }}>
      <p>GitHub couldn't find the releases. If the repository is private, you can check with a read-only token.</p>
      <label>GitHub token<TextField.Root name="token" type="password" autoComplete="off" required maxLength={255} /></label>
      <small>PowerAcorn sends the token to GitHub once and does not save it.</small>
      <Button type="submit" className="action" disabled={busy}>Check private releases</Button>
    </form>}
  </>
}

const command = 'sudo poweracorn -up'

export function UpdateDialog({ release, close }: { release: Release; close: () => void }) {
  const [copied, setCopied] = useState('')
  const current = (document.body.dataset.version ?? '').split('+')[0]
  async function copy() {
    try {
      await navigator.clipboard.writeText(command)
      setCopied('Copied')
    } catch { setCopied('Select the command and copy it manually.') }
  }
  // Release notes are untrusted text. Only the fixed repository link is clickable.
  const notes = release.notes?.replace(/^#+ +/gm, '').replaceAll('**', '').trim()
  return <EditDialog title="Update available" close={close}>
    <dl className="wizard-summary">
      <dt>Installed</dt><dd>v{current}</dd>
      <dt>Available</dt><dd>{release.tag}</dd>
    </dl>
    <h3>Update on your server</h3>
    <p>Wait for utility power, then run this command in a terminal on the PowerAcorn server.</p>
    <div className="update-command">
      <code translate="no">{command}</code>
      <Button className="secondary-action" type="button" onClick={() => void copy()}>
        {copied === 'Copied' ? <CheckIcon /> : <CopyIcon />} Copy command
      </Button>
    </div>
    {copied && <p role="status">{copied}</p>}
    <small>Already signed in as root? Run <code translate="no">poweracorn -up</code>.</small>
    <h3>Release notes</h3>
    {notes && <div className="release-summary" tabIndex={0}>{notes}</div>}
    <a href={releases + '/tag/' + encodeURIComponent(release.tag)} target="_blank" rel="noreferrer">Read the full release on GitHub</a>
  </EditDialog>
}
