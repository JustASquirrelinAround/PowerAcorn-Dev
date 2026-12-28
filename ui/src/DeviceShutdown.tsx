import { NetworkState } from './Availability'
import { useEffect, useState, useRef } from 'react'
import { Button, TextField } from '@radix-ui/themes'
import { toast } from 'sonner'
import { jsonBody, jsonRequest, requestMessage } from './api'
import { WindowsWarning } from './SSHFields'
import ShutdownTest from './ShutdownTest'
import EditDialog from './EditDialog'
import { Choice, Option, Toggle } from './Fields'
import { input, shutdownEndpoint as path, type ShutdownStates as States, type Operations, type Threshold } from './operations'
import { displayName, powerLabel, type useTelemetry, type UPSNames } from './telemetry'
import SSHLoginReport, { loginOutcome, type LoginReport } from './SSHLoginReport'

export const nutClientLabel = 'NUT – Device shuts itself down'
const unavailable = 'Could not confirm shutdown settings. Refresh the device list.'
const triggers = {
  charge: 'Battery charge',
  runtime: 'Remaining runtime',
  'time-on-battery': 'Time on battery',
  'low-battery': 'UPS reports low battery',
}

export function thresholdFor(settings: Operations, name: string): Threshold {
  const device = settings.devices[name]
  if (device?.threshold) return device.threshold
  const legacy = device && settings.shutdown[device.ups]
  if (legacy && !legacy.secondSupply && (legacy.target === name || legacy.additional?.includes(name))) {
    switch (legacy.trigger) {
      case 'charge': return { trigger: 'charge', limit: legacy.charge }
      case 'time-on-battery': return { trigger: legacy.trigger, limit: legacy.elapsed }
      case 'low-battery': return { trigger: legacy.trigger, limit: 0 }
      default: return { trigger: 'runtime', limit: legacy.runtime }
    }
  }
  return { trigger: 'charge', limit: 20 }
}

export function thresholdFrom(fields: FormData): Threshold {
  return { trigger: input(fields, 'trigger') as Threshold['trigger'], limit: Number(fields.get('limit')) }
}

export function condition({ trigger, limit }: Threshold) {
  switch (trigger) {
    case 'charge': return 'Battery at ' + limit + '% or less'
    case 'runtime': return limit + ' min or less remaining'
    case 'time-on-battery': return 'After ' + limit + ' min on battery'
    case 'low-battery': return 'UPS reports low battery'
  }
}

type PowerSource = { telemetry: ReturnType<typeof useTelemetry>; ups: string }

function TimingWarning({ telemetry, ups, value }: PowerSource & { value: Threshold }) {
  const { connection, snapshot } = telemetry
  const readings = connection === 'connected' && snapshot?.source === 'nut' && snapshot.quality === 'fresh'
    ? snapshot.devices.find(d => d.id === ups && !d.remote && !d.quality)?.readings : undefined
  const charge = readings?.['battery.charge.low']
  const seconds = readings?.['battery.runtime.low']
  let reason = ''
  if (value.trigger === 'low-battery') reason = 'Waiting for low battery leaves little time.'
  if (value.trigger === 'charge' && charge && value.limit <= charge + 5) reason = 'This UPS reports low battery at ' + charge + '%.'
  if (value.trigger === 'runtime' && seconds && value.limit * 60 <= seconds + 60) {
    const remaining = seconds % 60 === 0 ? seconds / 60 + ' min' : seconds + ' seconds'
    reason = 'This UPS reports low battery at ' + remaining + ' remaining.'
  }
  if (!reason || (value.trigger !== 'low-battery' && !value.limit)) return null
  return <p className="caution" role="status">{reason} NUT may shut down the PowerAcorn server first. Choose an earlier trigger to give this device time to shut down.</p>
}

export function ThresholdFields({ value, later, telemetry, ups }: PowerSource & { value: Threshold; later: boolean }) {
  const [trigger, setTrigger] = useState(value.trigger)
  const [limit, setLimit] = useState<string>()
  const suggested = later && trigger === 'charge' ? 10 : trigger === value.trigger ? value.limit : trigger === 'charge' ? 20 : 5
  return <>
    <label htmlFor="device-trigger">When should this device shut down?</label>
    <Choice id="device-trigger" name="trigger" value={trigger} onValueChange={v => { setTrigger(v as Threshold['trigger']); setLimit(undefined) }}>
      {Object.entries(triggers).map(([key, label]) => <Option key={key} value={key}>{label}</Option>)}
    </Choice>
    {trigger !== 'low-battery' && <>
      <label htmlFor="device-limit">{trigger === 'charge' ? 'Charge remaining (%)' : trigger === 'runtime' ? 'Minutes remaining' : 'Minutes on battery'}</label>
      <TextField.Root id="device-limit" key={trigger} required type="number" min={1} max={trigger === 'charge' ? 100 : 120}
        name="limit" value={limit ?? suggested} onChange={event => setLimit(event.target.value)} />
    </>}
    <TimingWarning telemetry={telemetry} ups={ups} value={{ trigger, limit: Number(limit ?? suggested) }} />
    {trigger === 'time-on-battery' && <small>The timer resets when utility power returns.</small>}
  </>
}

function laterThan(router: Threshold, other: Threshold) {
  if (router.trigger !== other.trigger || router.trigger === 'low-battery') return false
  return router.trigger === 'time-on-battery' ? router.limit > other.limit : router.limit < other.limit
}

function NetworkWarning({ settings, name, states }: { settings: Operations; name: string; states?: States }) {
  const device = settings.devices[name]
  const threshold = thresholdFor(settings, name)
  const conflicts = Object.entries(settings.devices).filter(([id, other]) => {
    if (id === name || other.ups !== device.ups || (states && !states[id]?.enabled && other.adapter !== 'native-nut')) return false
    if (device.router) return !other.ssh || !laterThan(threshold, thresholdFor(settings, id))
    return other.router && other.ssh && !laterThan(thresholdFor(settings, id), threshold)
  }).map(([id]) => id)
  if (!conflicts.length) return null
  const providers = device.router ? name : conflicts.join(', ')
  const dependents = device.router ? conflicts.join(', ') : name
  return <p className="caution" role="alert">
    <strong>{providers} could cut network access to {dependents}.</strong> Set {providers} to shut down later than {dependents}.
  </p>
}

function shutdownCondition(ups: string, { trigger, limit }: Threshold) {
  switch (trigger) {
    case 'charge': return `${ups} is on battery and its charge falls to ${limit}% or less`
    case 'runtime': return `${ups} is on battery and its estimated runtime falls to ${limit} min or less`
    case 'time-on-battery': return `${ups} has been on battery for ${limit} min`
    case 'low-battery': return `${ups} is on battery and reports low battery`
  }
}

function Preview({ name, settings, names, states, telemetry }: Pick<Props, 'settings' | 'names' | 'telemetry'> & { name: string; states?: States }) {
  const device = settings.devices[name]
  const ssh = device.ssh!
  const threshold = thresholdFor(settings, name)
  const ups = displayName(device.ups, names)
  const { connection, snapshot } = telemetry
  const reading = connection === 'connected' && snapshot?.quality === 'fresh' ? snapshot.devices.find(v => v.id === device.ups && !v.quality) : undefined
  const status = reading ? powerLabel(reading).toLowerCase() : 'unavailable'
  return <>
    <div className="live-plan">
      <strong>{ups} is {status}.</strong>
      {ssh.shutdown ? <p>If {shutdownCondition(ups, threshold)}, PowerAcorn {states?.[name]?.enabled ? 'will' : 'would'} run <code>{ssh.shutdown}</code> on <bdi>{ssh.ip}</bdi> as user <bdi>{ssh.user}</bdi>.</p> : <p>Choose a shutdown command to complete this plan.</p>}
      {!reading && <small>Shutdown waits for fresh on-battery readings.</small>}
    </div>
    <WindowsWarning command={ssh.shutdown} />
    <TimingWarning telemetry={telemetry} ups={device.ups} value={threshold} />
    <NetworkWarning settings={settings} name={name} states={states} />
    <p><small>Allow time for this device to shut down before the server. NUT’s forced shutdown signal (FSD) won’t start an SSH shutdown.</small></p>
    <p>{!states ? 'Shutdown status unavailable.' : states[name]?.enabled ? 'Shutdown is on.' : 'Shutdown is off. No command will run.'} Preview never connects to the device.</p>
  </>
}

type Props = {
  telemetry: ReturnType<typeof useTelemetry>
  settings: Operations; revision: string; names: UPSNames; busy: boolean
  edit: (name: string, on?: boolean) => void; share: (ups: string) => void
}

export function DeviceList({ telemetry, settings, revision, names, busy, edit, share }: Props) {
  const [states, setStates] = useState<States>()
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [unreachable, setUnreachable] = useState(false)
  const [refresh, setRefresh] = useState(0)
  const [dialog, setDialog] = useState<{ name: string; type: 'enable' | 'preview' | 'test' | 'shutdown' }>()
  const [report, setReport] = useState<LoginReport>()
  const serial = useRef(0)
  const rows = Object.entries(settings.devices)
  const hasSSH = rows.some(([, d]) => d.ssh)
  useEffect(() => {
    if (!hasSSH || saving) return
    const controller = new AbortController()
    async function load() {
      const id = ++serial.current
      try {
        const response = await jsonRequest<States>(path, unavailable, { signal: controller.signal })
        if (id === serial.current && !controller.signal.aborted) { setStates(response); setUnreachable(false) }
      } catch {
        if (id === serial.current && !controller.signal.aborted) { setStates(undefined); setUnreachable(true) }
      }
    }
    void load()
    const timer = window.setInterval(() => { if (!document.hidden) void load() }, 10000)
    return () => { controller.abort(); clearInterval(timer) }
  }, [revision, hasSSH, saving, refresh])

  async function change(name: string, password?: string) {
    const enabled = password !== undefined
    setSaving(true)
    setError('')
    ++serial.current
    try {
      const res = await jsonRequest<States>(path, unavailable, jsonBody({ name, enabled, password, revision }))
      if (!!res[name]?.enabled !== enabled) throw new Error(unavailable)
      setStates(res)
      setDialog(undefined)
      toast.success('Shutdown turned ' + (enabled ? 'on' : 'off') + ' for ' + name + '.')
    } catch (e) {
      setStates(undefined)
      setError(requestMessage(e, unavailable))
    } finally { setSaving(false) }
  }

  async function test(name: string) {
    const endpoint = '/api/v1/protected-devices/ssh-key'
    const fallback = 'Could not test the connection. Check SSH access and try again.'
    setDialog({ name, type: 'test' })
    setSaving(true)
    setReport({ interactive: false })
    setError('')
    try {
      const base = { name, revision, purpose: 'password' }
      const status = await jsonRequest<{ result: string; revision?: string }>(endpoint, fallback, jsonBody({ ...base, action: 'status' }))
      if (status.result !== 'password-ready' || !status.revision) {
        setError(status.result === 'key-missing' ? 'Open Edit and enter the device SSH password first.' : fallback)
        return
      }
      const reply = await jsonRequest<{ result: string; keyboardInteractive?: boolean; permission?: LoginReport['permission'] }>(endpoint, fallback,
        jsonBody({ ...base, action: settings.devices[name].ssh?.shutdown ? 'check-command' : 'authenticate', expected: status.revision }))
      const result = loginOutcome(reply.result)
      if (!result) setError(reply.result === 'busy' ? 'Another check just ran. Try again in a moment.' : fallback)
      else setReport({ result, interactive: !!reply.keyboardInteractive,
        permission: result === 'authenticated' && settings.devices[name].ssh?.shutdown ? reply.permission ?? 'unconfirmed' : undefined })
    } catch (e) { setError(requestMessage(e, fallback)) }
    finally { setSaving(false) }
  }

  function close() { setDialog(undefined); setError('') }
  const target = dialog && settings.devices[dialog.name]
  return <>
    {!rows.length && <p className="table-description">Add a device to choose when it shuts down on battery.</p>}
    {hasSSH && !states && !saving && <p className="table-description" role="status">{unreachable ? 'Shutdown status unavailable.' : 'Checking shutdown settings…'}
      <Button variant="ghost" className="text-action" onClick={() => setRefresh(value => value + 1)}>Refresh</Button></p>}
    {error && !dialog && <p role="alert" className="feedback-error">{error}</p>}
    {rows.map(([name, d]) => {
      const state = states?.[name]
      const on = !!state?.enabled
      const ready = !!d.ssh?.fingerprint && !!d.ssh.shutdown
      return <section key={name} aria-label={name} className="device-line">
        <div className="device-name">
          <Button variant="ghost" type="button" className="record-edit" aria-label={'Edit ' + name} onClick={() => edit(name, on)} disabled={busy || saving}><span>{name}</span><span className="edit-hint">Edit</span></Button>
          <small>{d.address}{d.ssh && d.router && ' · Provides the network'}</small>
          {on && state?.availability && <NetworkState value={state.availability} />}
        </div>
        <div className="device-source"><strong>{displayName(d.ups, names)}</strong>
          <small>{d.ssh ? condition(thresholdFor(settings, name)) : d.adapter === 'ssh' ? 'Finish SSH setup' : nutClientLabel}</small>
        </div>
        {d.ssh && <div className="mode-switch" data-on={on}>
          <span className="switch-label">Automatic shutdown</span>
          <span>{states ? (on ? 'On' : 'Off') : 'Unknown'}</span>
          <Toggle aria-label={'Shutdown for ' + name} checked={on} disabled={busy || saving || !states || (!on && !ready)}
            onCheckedChange={checked => { setError(''); if (checked) setDialog({ name, type: 'enable' }); else void change(name) }} />
        </div>}
        <div className="device-tools">
          {d.ssh ? <>
            <Button className="secondary-action" disabled={saving || busy} onClick={() => d.ssh?.fingerprint ? void test(name) : edit(name, on)}>Test connection</Button>
            <Button className="secondary-action" disabled={saving || busy} onClick={() => { setError(''); setDialog({ name, type: 'preview' }) }}>Preview</Button>
            {ready && <Button className="secondary-action test-shutdown" disabled={saving || busy}
              onClick={() => { setError(''); setDialog({ name, type: 'shutdown' }) }}>Test shutdown…</Button>}
          </> : d.adapter === 'ssh' ? <Button className="secondary-action" onClick={() => edit(name)}>Set up SSH</Button> :
            <Button variant="ghost" className="secondary-action" onClick={() => share(d.ups)}>NUT sharing</Button>}
        </div>
        {d.ssh && !ready && <p className="device-result">{d.ssh.fingerprint ? 'Edit this device to choose a shutdown command.' : 'Open Edit to finish setting up the SSH login.'}</p>}
        {state?.result && <p className="device-result" role="status">{state.result}</p>}
      </section>
    })}
    {dialog?.type === 'shutdown' && target?.ssh && <ShutdownTest
      name={dialog.name} ssh={target.ssh} router={target.router} revision={revision} close={close}
      telemetry={telemetry} ups={target.ups} upsName={displayName(target.ups, names)} />}
    {dialog && dialog.type !== 'shutdown' && target?.ssh && <EditDialog title={dialog.type === 'test' ? 'Test connection' : dialog.type === 'preview' ? 'Shutdown preview' : 'Turn on shutdown for ' + dialog.name + '?'}
      busy={saving} close={close} confirmation={dialog.type === 'enable' ? 'This device can shut down automatically during a power outage.' : undefined}>
      {dialog.type === 'test' ? <>
        <p>{dialog.name} · {target.ssh.user}@{target.ssh.ip}</p>
        {!error && report && <SSHLoginReport report={report} />}
      </> : dialog.type === 'preview' ? <Preview name={dialog.name} settings={settings} names={names} states={states} telemetry={telemetry} /> : <>
        <div className="live-plan">
          <strong>{dialog.name} · {target.ssh.user}@{target.ssh.ip}:{target.ssh.port}</strong>
          <p>When {shutdownCondition(displayName(target.ups, names), thresholdFor(settings, dialog.name))}, PowerAcorn will run <code>{target.ssh.shutdown}</code>.</p>
        </div>
          <WindowsWarning command={target.ssh.shutdown} />
          <TimingWarning telemetry={telemetry} ups={target.ups} value={thresholdFor(settings, dialog.name)} />
          <NetworkWarning settings={settings} name={dialog.name} states={states} />
          <form className="name-editor" onSubmit={event => {
            event.preventDefault()
            const fields = new FormData(event.currentTarget)
            event.currentTarget.reset()
            void change(dialog.name, String(fields.get('password') ?? ''))
          }}>
            <label htmlFor="switch-password">Administrator password</label>
            <TextField.Root id="switch-password" type="password" name="password" autoComplete="current-password" maxLength={256} required />
            <Button type="submit" className="action" disabled={saving}>{saving ? 'Saving…' : 'Turn on shutdown'}</Button>
          </form>
      </>}
      {error && <p className="feedback-error" role="alert">{error}</p>}
    </EditDialog>}
  </>
}
