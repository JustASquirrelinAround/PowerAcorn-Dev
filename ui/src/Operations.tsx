import { Button, Spinner, TextField } from '@radix-ui/themes'
import { Check, Choice, Option } from './Fields'
import { RestoreChecklist, RestorePreview } from './RestorePreview'
import Confirmation from './Confirmation'
import { Timestamp } from './DateTime'
import MailDelivery from './MailDelivery'
import { useEffect, useState } from 'react'
import { eventNames, type PowerEvent } from './powerEvents'
import type { InventoryDevice } from './NUTImport'
import { ProtectedDevices } from './Protection'
import EditDialog from './EditDialog'
import Help from './Help'
import { jsonRequest } from './api'
import { backupSources, migrate, settingsEndpoint, useOperations, type Backup, type SettingsEditor } from './operations'
import { displayName, type UPSNames, type useTelemetry } from './telemetry'

function Notifications({ settings, save, busy, names, ids, clearFeedback, error: saveError }: SettingsEditor & { ids: string[] }) {
  const [choosing, setChoosing] = useState(false)
  const [events, setEvents] = useState<PowerEvent[]>([])
  const [error, setError] = useState(false)
  const [loading, setLoading] = useState(true)
  const [mailBusy, setMailBusy] = useState(true)
  const [refresh, setRefresh] = useState(0)
  useEffect(() => {
    const request = new AbortController()
    void jsonRequest<PowerEvent[]>('/api/v1/history', 'Could not load power events.', { signal: request.signal })
      .then(value => { if (!request.signal.aborted) { setEvents(value); setError(false) } })
      .catch(() => { if (!request.signal.aborted) setError(true) })
      .finally(() => { if (!request.signal.aborted) setLoading(false) })
    return () => request.abort()
  }, [refresh])
  const displayed = events.filter(event => settings.notifications.includes(event.kind))

  return <>
    <div className="heading">
      <h1>Alerts</h1>
      <Button variant="ghost" type="button" className="text-action" disabled={loading || mailBusy || busy}
        onClick={() => { setLoading(true); setRefresh(value => value + 1) }}>
        {loading ? 'Refreshing…' : 'Refresh'}
      </Button>
    </div>
    <MailDelivery names={names} ids={ids} refresh={refresh} busy={mailBusy} setBusy={setMailBusy} />
    <section className="management recent inbox-rules" aria-labelledby="inbox-heading">
      <div className="action-row">
        <h2 id="inbox-heading">Recent alerts</h2>
        <Button className="secondary-action" disabled={busy} onClick={() => { clearFeedback(); setChoosing(true) }}>Choose events</Button>
      </div>
      {choosing && <EditDialog title="Choose events for recent alerts" busy={busy} close={() => setChoosing(false)}>
        <p>This list shows up to 40 matching events. Clear all the boxes to hide events here. Email delivery and History are unchanged.</p>
        <form key={settings.notifications.join(',')} className="nut-import" onChange={clearFeedback} onSubmit={event => {
          event.preventDefault()
          const notifications = new FormData(event.currentTarget).getAll('kind').map(String)
          void save({ ...settings, notifications }, 'Recent alert filters saved.').then(ok => { if (ok) setChoosing(false) })
        }}>
          <fieldset disabled={busy}><legend>Event types</legend>
            {Object.entries(eventNames).map(([kind, label]) => <label key={kind} className="import-device">
              <Check name="kind" value={kind} defaultChecked={settings.notifications.includes(kind)} /> {label}
            </label>)}
          </fieldset>
          {saveError && <p className="feedback-error" role="alert">{saveError}</p>}
          <Button type="submit" className="action" disabled={busy}>{busy ? 'Saving…' : 'Save filters'}</Button>
        </form>
      </EditDialog>}
      {error && <p className="feedback-error" role="alert">{displayed.length > 0 ? 'Refresh failed. Showing events from the last successful check.' : 'Could not load events. Select Refresh to try again.'}</p>}
      {displayed.length > 0 ? <ol>{displayed.slice(0, 40).map(event => <li key={event.id}>
        <Timestamp value={event.at} />
        <span>{eventNames[event.kind]}{event.target && ` · ${event.target}`}{event.beforeGap && ' (detected after a reading gap)'} · {event.device ? displayName(event.device, names) : 'Local NUT server'}</span>
      </li>)}</ol> : loading ? <p role="status"><Spinner aria-hidden="true" />Loading power events…</p> : !error &&
        <p>{settings.notifications.length ? 'No recent events match these filters.' : 'Select event types above to see alerts here.'}</p>}
    </section>
  </>
}

function BackupSettings({ current, inventory, navigate, restore, busy, clearFeedback, saveError, destinations, names }: { current: SettingsEditor['settings']; inventory: InventoryDevice[]; navigate: (section: string) => void; destinations: string[]; names: UPSNames; saveError: string; clearFeedback: () => void; restore: (backup: Backup, password: string) => Promise<boolean>; busy: boolean }) {
  const [open, setOpen] = useState(false)
  const [completed, setCompleted] = useState(false)
  const [backup, setBackup] = useState<Backup>()
  const [mapping, setMapping] = useState(new Map<string, string>())
  const sources = backup ? backupSources(backup) : []
  const conflict = new Set(sources.map(id => mapping.get(id) ?? id)).size !== sources.length
  const [error, setError] = useState('')
  const [reading, setReading] = useState(false)

  async function review(file?: File) {
    clearFeedback()
    setBackup(undefined)
    setMapping(new Map())
    setError('')
    if (!file) return
    setReading(true)
    try {
      if (file.size > 512 * 1024) {
        setError('This backup is too large. Choose an operations settings backup of 512 KB or less.')
        return
      }
      let parsed: Backup
      try {
        parsed = JSON.parse(await file.text()) as Backup
      } catch {
        setError('Could not read this backup. Choose a PowerAcorn operations settings JSON file.')
        return
      }
      if (![1, 2].includes(parsed?.version) ||
        (parsed.inventory != null && (!Array.isArray(parsed.inventory) || parsed.inventory.some(d => typeof d?.id !== 'string'))) ||
        (parsed.names != null && (typeof parsed.names !== 'object' || Object.values(parsed.names).some(n => typeof n !== 'string'))) || !parsed.settings ||
        !Array.isArray(parsed.settings.notifications) || Object.keys(parsed.settings).length !== 5 ||
        ![parsed.settings.batteries, parsed.settings.devices, parsed.settings.shutdown, parsed.settings.recovery]
          .every(section => section !== null && typeof section === 'object' && !Array.isArray(section))) {
        setError('This file doesn’t match the current backup format. Choose a PowerAcorn settings backup (version 1 or 2).')
        return
      }
      try {
        if (backupSources(parsed).some(id => !id || typeof id !== 'string') ||
          parsed.settings.notifications.some(value => typeof value !== 'string') ||
          Object.values(parsed.settings.devices).some(d => typeof d.address !== 'string' || !['ssh', 'native-nut'].includes(d.adapter) ||
            (d.threshold && typeof d.threshold.limit !== 'number')) ||
          Object.values(parsed.settings.batteries).some(d => typeof d.installed !== 'string' || typeof d.review !== 'string') ||
          Object.values(parsed.settings.shutdown).some(d =>
            (d.additional != null && !Array.isArray(d.additional)) ||
            ['runtime' in d ? d.runtime : undefined, 'elapsed' in d ? d.elapsed : undefined, 'charge' in d ? d.charge : undefined].some(n => n != null && typeof n !== 'number'))) throw new Error()
        setBackup(parsed)
      } catch { setError('Check the UPS identifiers, dates and device settings in this backup.') }
    } finally {
      setReading(false)
    }
  }

  return <section className="notice ups-setup operation-panel">
    <h2>Settings backup</h2>
    <p>Includes UPS names, saved inventory, battery service records, linked devices, shutdown thresholds and recent alert filters.</p>
    <div className="action-row">
      <a href={settingsEndpoint + '/backup'} download="poweracorn-operations.json">Download settings backup</a>
      <Button className="secondary-action" disabled={busy} onClick={() => { clearFeedback(); setOpen(true) }}>Restore from a backup</Button>
    </div>
    {completed && <RestoreChecklist settings={current} navigate={navigate} />}
    <Help title="Backup exclusions">
      <p>Keep a separate backup of NUT driver settings. This file also leaves out event history, email server settings, passwords and API tokens. On a new server, set up your UPS first and enter device passwords again after the restore.</p>
    </Help>
    {open && <EditDialog title="Restore from a backup" busy={busy || reading} close={() => { setOpen(false); setBackup(undefined); setError('') }}>
      {saveError && <p className="feedback-error" role="alert">{saveError}</p>}
      <div className="name-editor operation-restore">
        <label htmlFor="operations-backup">Choose a backup to review</label>
        <input type="file" id="operations-backup" accept="application/json,.json" disabled={reading || busy}
          onChange={event => void review(event.currentTarget.files?.[0])} />
      </div>
      {reading && <p role="status">Reviewing the backup file…</p>}
      {error && <p role="alert" className="feedback-error">{error}</p>}
      {backup && <form className="name-editor" onSubmit={event => {
        event.preventDefault()
        const form = event.currentTarget
        const password = String(new FormData(form).get('password') ?? '')
        if (conflict) return
        form.querySelector<HTMLInputElement>('#restore-operations-password')!.value = ''
        void restore(migrate(backup, mapping), password).then(restored => { if (restored) { setBackup(undefined); setOpen(false); setCompleted(true) } })
      }}>
        <p className="caution">Restoring replaces the current operations settings with this file’s settings. Restored devices start with shutdown off. Download a backup first if you want to keep your current settings.</p>
        {backup.version === 2 && <p>Existing UPS names and inventory on this server take priority.</p>}
        {!!sources.length && !!destinations.length && <fieldset className="name-editor">
          <legend>Match UPS devices</legend>
          <small>On a replacement server, choose the UPS that should receive each record.</small>
          {sources.map(id => <label key={id}>{backup.names && Object.hasOwn(backup.names, id) ? backup.names[id] + ' · ' : ''}{id}
            <Choice value={mapping.get(id) ?? id} onValueChange={value => setMapping(new Map(mapping).set(id, value))}>
              <Option value={id}>Keep {id}</Option>
              {destinations.filter(d => d !== id).map(d => <Option key={d} value={d}>{displayName(d, names)}{names[d] ? ' · ' + d : ''}</Option>)}
            </Choice>
          </label>)}
          {conflict && <p role="alert" className="feedback-error">Choose a different destination for each UPS.</p>}
        </fieldset>}
        {!conflict && <RestorePreview backup={migrate(backup, mapping)} current={current} names={names} inventory={inventory} />}
        <label htmlFor="restore-operations-password">Administrator password</label>
        <TextField.Root required type="password" id="restore-operations-password" name="password" maxLength={256} autoComplete="current-password" />
        <Button type="submit" className="action destructive" disabled={busy || conflict}>{busy ? 'Restoring settings…' : 'Restore operations settings'}</Button>
      </form>}
    </EditDialog>}
  </section>
}

export default function Operations({ title, telemetry, names, inventory, onRestored, navigate }: {
  navigate: (section: string) => void
  onRestored: () => void
  title: string; telemetry: ReturnType<typeof useTelemetry>; names: UPSNames; inventory: InventoryDevice[]
}) {
  const state = useOperations()
  const { lastDeviceIDs } = telemetry
  const settings = state.current?.settings
  const ids = [...new Set([...lastDeviceIDs, ...inventory.map(device => device.id),
    ...Object.keys(settings?.batteries ?? {}), ...Object.values(settings?.devices ?? {}).map(device => device.ups)])].sort()
  const busy = state.loading || state.saving
  const editor = settings ? { settings, busy, names, save: state.save, error: state.error, clearFeedback: state.clearFeedback } : undefined

  return <>
    {title === 'Alerts' && !editor && <div className="heading"><h1>Alerts</h1></div>}
    {state.error && <div className="operation-feedback"><p role="alert" className="feedback-error">{state.error}</p>
      <Button variant="ghost" type="button" className="text-action" disabled={busy} onClick={state.reload}>Reload settings</Button></div>}
    {state.message && <Confirmation>{state.message}</Confirmation>}
    {state.loading && <p role="status"><Spinner aria-hidden="true" />Loading operations settings…</p>}
    {editor && state.current && title === 'Other devices' && <ProtectedDevices {...editor} telemetry={telemetry} ids={ids} revision={state.current.revision} />}
    {editor && title === 'Alerts' && <Notifications {...editor} ids={ids} />}
    {editor && title === 'Backup and restore' && <BackupSettings current={editor.settings} navigate={navigate} inventory={inventory} names={names} destinations={[...new Set([...lastDeviceIDs, ...inventory.map(d => d.id)])]}
      restore={async (backup, password) => {
        const ok = await state.restore(backup, password)
        if (ok) onRestored()
        return ok
      }} saveError={state.error} busy={busy} clearFeedback={state.clearFeedback} />}
  </>
}
