import { SystemInfo, Software, type AboutInfo } from './About'
import type { Device, UPSNames } from './telemetry'
import { UpdateSettings, type Updates } from './Updates'
import { Button, Spinner } from '@radix-ui/themes'
import { Toggle } from './Fields'
import Help from './Help'
import Confirmation from './Confirmation'
import { useEffect, useState } from 'react'
import { jsonBody, jsonRequest, requestMessage } from './api'

const endpoint = '/api/v1/system/monitor-access'
type MonitorAccess = { showNames?: boolean; requireSignIn: boolean; revision: number }
export type BuildInfo = { version: string; architecture: string; toolchain: string; sha256?: string }

export function MonitorAccessSettings({ onChanged }: { onChanged: (required: boolean) => void }) {
  const [current, setCurrent] = useState<MonitorAccess>()
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState(false)
  const [reload, setReload] = useState(0)

  useEffect(() => {
    const request = new AbortController()
    const fallback = 'Could not load monitor access settings.'
    void jsonRequest<MonitorAccess>(endpoint, fallback, { signal: request.signal })
      .then(result => {
        if (request.signal.aborted) return
        setCurrent(result)
        onChanged(result.requireSignIn)
      })
      .catch(cause => { if (!request.signal.aborted) setError(requestMessage(cause, fallback)) })
    return () => request.abort()
  }, [onChanged, reload])

  async function save(required: boolean, share = false) {
    if (!current || saving) return
    const fallback = 'Could not save monitor access settings.'
    setSaving(true)
    setSaved(false)
    setError('')
    try {
      const result = await jsonRequest<MonitorAccess>(endpoint, fallback,
        jsonBody({ requireSignIn: required, showNames: !required && share, revision: current.revision }))
      setCurrent(result)
      onChanged(result.requireSignIn)
      setSaved(true)
    } catch (cause) {
      setError(requestMessage(cause, fallback))
    } finally {
      setSaving(false)
    }
  }

  return <section className="notice ups-setup operation-panel" aria-labelledby="monitor-access-title">
    <h2 id="monitor-access-title">Monitor access</h2>
    <p id="monitor-access-help">Turn this on to hide readings without sign-in on both HTTPS and HTTP. API tokens still work. Changes apply immediately.</p>
    {current ? <div className="name-editor">
      <label className="import-device">
        <Toggle checked={current.requireSignIn} disabled={saving} aria-describedby="monitor-access-help"
          onCheckedChange={checked => void save(checked)} />
        Require sign-in for UPS readings
      </label>
      {!current.requireSignIn && <>
        <label className="import-device"><Toggle checked={Boolean(current.showNames)} disabled={saving} aria-describedby="share-names"
          onCheckedChange={checked => void save(false, checked)} />
          Show UPS names without sign-in
        </label>
        <small id="share-names">Leave off to show UPS 1, UPS 2 and so on. Turn on to show saved names to anyone who can reach the monitor.</small>
      </>}
      {saving && <small role="status">Saving…</small>}
    </div> : !error && <p role="status"><Spinner aria-hidden="true" />Loading monitor access…</p>}
    {saved && <Confirmation>Monitor access saved.</Confirmation>}
    {error && <>
      <p className="feedback-error" role="alert">{error}</p>
      <Button variant="ghost" type="button" className="text-action" onClick={() => {
        setError('')
        setCurrent(undefined)
        setReload(value => value + 1)
      }}>Reload monitor access</Button>
    </>}
  </section>
}

export function InstalledBuild({ updates, devices, names }: { updates: Updates; devices: Device[]; names: UPSNames }) {
  const [build, setBuild] = useState<AboutInfo>()
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    const request = new AbortController()
    void jsonRequest<AboutInfo>('/api/v1/system/build', 'Could not load the installed build.', { signal: request.signal })
      .then(result => { if (!request.signal.aborted) setBuild(result) })
      .catch(() => { if (!request.signal.aborted) setFailed(true) })
    return () => request.abort()
  }, [])

  const sequence = build?.version.match(/-preview\.(\d+)/)?.[1]
  return <>
    <section className="notice ups-setup operation-panel about-panel" aria-labelledby="installed-build-title">
      <h2 id="installed-build-title">Installed build</h2>
      {build ? <>
        <dl className="wizard-summary">
          <dt>Version</dt><dd><code translate="no">{build.revision && !build.version.endsWith('.dirty') ? build.version.split('+')[0] : build.version}</code></dd>
          {sequence && <><dt>Build</dt><dd>{sequence}</dd></>}
          {build.revision && <><dt>Source revision</dt><dd><code translate="no">{build.revision.slice(0, 12)}</code></dd></>}
          <dt>Platform</dt><dd><code translate="no">{build.architecture}</code></dd>
        </dl>
        <UpdateSettings updates={updates} />
        <Help title="Upgrade or uninstall">
          <p>When utility power is stable, run <code>sudo poweracorn -up</code> on the server. If you’re signed in as root, run <code>poweracorn -up</code>.</p>
          <p>To remove PowerAcorn, switch off device shutdowns first. Run <code>sudo poweracorn uninstall --confirm</code> on the server. This stops SSH shutdowns and alerts. NUT, its server protection and saved PowerAcorn data stay in place.</p>
        </Help>
        <SystemInfo build={build} devices={devices} names={names} />
        <Help title="Technical build details">
          <p>Use the SHA-256 value to check the exact program running on this server.</p>
          <dl className="wizard-summary">
            <dt>Go version</dt><dd><code translate="no">{build.toolchain}</code></dd>
            <dt>Executable SHA-256</dt><dd>{build.sha256 ? <code translate="no">{build.sha256}</code> : 'Unavailable'}</dd>
          </dl>
        </Help>
      </> : failed ? <p role="alert" className="feedback-error">Could not load the installed build.</p> : <p role="status"><Spinner aria-hidden="true" />Loading installed build…</p>}
    </section>
    {build && <Software build={build} />}
  </>
}
