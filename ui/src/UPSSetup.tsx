import { DateTimeSettings } from './DateTime'
import { Button, TextField } from '@radix-ui/themes'
import { Check, Choice, Option } from './Fields'
import { useCallback, useEffect, useRef, useState } from 'react'
import { jsonRequest, requestMessage } from './api'
import Help from './Help'

type Device = { id: string; label: string; driver?: string }
type Result = { ready: boolean; devices?: Device[]; message?: string; issue?: string; identifier?: string; additional?: string[] }
type Step = 'select' | 'review' | 'done'

const endpoint = '/api/v1/ups-setup'
const scanFailure = 'Could not scan for a USB UPS. Select Scan again. If the problem continues, check the PowerAcorn setup service on the host.'
const applyFailure = 'Could not confirm whether setup finished. Reopen UPS setup and check for the device before trying again.'

const maxDevices = 4

function USBPermissions({ device, expanded = false }: { device?: string; expanded?: boolean }) {
  const [, vendor, product] = /^([a-f0-9]{4}):([a-f0-9]{4})$/.exec(device ?? '') ?? []
  return (
    <Help key={String(expanded)} expanded={expanded} title="Fix USB permissions">
      <p>If the UPS was connected before Network UPS Tools (NUT) was installed, Linux may need to grant the driver access again.</p>
      <p>Unplug and reconnect just the USB data cable. Leave the UPS and connected equipment powered, then retry setup.</p>
      {vendor && product && <>
        <p>If you can’t reach the cable, run this on the Linux computer running PowerAcorn to refresh permissions for this USB device. Then apply setup again.</p>
        <pre translate="no">{`sudo udevadm control --reload-rules &&
sudo udevadm trigger --action=change \\
  --subsystem-match=usb --settle \\
  --attr-match=idVendor=${vendor} \\
  --attr-match=idProduct=${product}`}</pre>
      </>}
    </Help>
  )
}

export function ShutdownNextStep({ onShutdown }: { onShutdown: () => void }) {
  return <Button type="button" variant="ghost" className="text-action" onClick={onShutdown}>Next step · Turn on server protection</Button>
}

export default function UPSSetup({ onClose, onConfigured, onApply, onShutdown }: { onShutdown: () => void; onClose: () => void; onConfigured: () => void; onApply: () => void }) {
  const [devices, setDevices] = useState<Device[]>([])
  const [selected, setSelected] = useState<string[]>([])
  const [names, setNames] = useState<Record<string, string>>({})
  const [identifiers, setIdentifiers] = useState<string[]>([])
  const [step, setStep] = useState<Step>('select')
  const [busy, setBusy] = useState(true)
  const [applying, setApplying] = useState(false)
  const [message, setMessage] = useState('Looking for USB UPS devices…')
  const [error, setError] = useState(false)
  const [driverFailed, setDriverFailed] = useState(false)
  const heading = useRef<HTMLHeadingElement>(null)
  const scanRequest = useRef<AbortController | null>(null)
  const selection = devices.filter(device => selected.includes(device.id))
  const multiple = devices.length > 1
  const group = selection.length > 1
  const nameFor = (id: string) => names[id]?.trim() ?? ''
  function displayNameField(device: Device, index: number) {
    return <div className="usb-name">
      <label htmlFor={`setup-name-${index}`}>UPS display name{multiple && <span className="visually-hidden"> for {device.label}</span>}</label>
      <TextField.Root id={`setup-name-${index}`} value={names[device.id] ?? ''} maxLength={64} autoComplete="off" placeholder="Use generated identifier"
        aria-describedby="setup-name-help" onChange={event => setNames({ ...names, [device.id]: event.currentTarget.value })} />
    </div>
  }

  const scan = useCallback(async () => {
    scanRequest.current?.abort()
    const request = new AbortController()
    scanRequest.current = request
    setBusy(true)
    setError(false)
    setMessage('Looking for USB UPS devices…')
    setDevices([])
    setSelected([])
    setNames({})
    setDriverFailed(false)
    try {
      const result = await jsonRequest<Result>(endpoint, scanFailure, { signal: request.signal })
      if (request.signal.aborted) return
      const detected = result.ready ? result.devices ?? [] : []
      setDevices(detected)
      if (detected.length === 1) setSelected([detected[0].id])
      setMessage(result.message || (detected.length ?
        detected.length > 1 ? 'Select up to four devices for this installation. Each gets a separate NUT identifier.' : 'Review the detected UPS and give it an optional display name.' :
        'No supported USB UPS found. Check the data cable and scan again.'))
      setError(!result.ready || result.issue === 'ambiguous-usb')
    } catch (failure) {
      if (!request.signal.aborted) {
        setError(true)
        setMessage(requestMessage(failure, scanFailure))
      }
    } finally {
      if (!request.signal.aborted) setBusy(false)
    }
  }, [])

  useEffect(() => {
    void scan()
    return () => scanRequest.current?.abort()
  }, [scan])
  useEffect(() => { heading.current?.focus() }, [step])

  async function apply() {
    if (applying || !selection.length) return
    onApply()
    setApplying(true)
    setError(false)
    setDriverFailed(false)
    setMessage('Backing up settings, starting the UPS driver, and checking for readings…')
    const body = new URLSearchParams()
    for (const device of selection) {
      body.append('device', device.id)
      body.append('name', nameFor(device.id))
    }
    try {
      const result = await jsonRequest<Result>(endpoint, applyFailure, { method: 'POST', body })
      setMessage(result.message || (result.ready ? 'UPS connected. PowerAcorn verified its readings.' : applyFailure))
      setError(!result.ready || result.issue === 'ambiguous-usb')
      setDriverFailed(result.issue === 'driver-start')
      if (result.ready) {
        setIdentifiers(result.identifier ? [result.identifier, ...result.additional ?? []] : [])
        setStep('done')
        onConfigured()
      }
    } catch (failure) {
      setError(true)
      setMessage(requestMessage(failure, applyFailure))
    } finally {
      setApplying(false)
    }
  }

  return (
    <section className="notice ups-wizard" aria-labelledby="ups-wizard-heading">
      <h2 id="ups-wizard-heading" ref={heading} tabIndex={-1}>Set up your USB UPS</h2>
      {message && <p className={error ? 'feedback-error' : undefined} role={error ? 'alert' : 'status'}>{message}</p>}
      {step === 'select' && (
        <>
          {devices.length > 0 && <p>Choose the UPS connected by USB and give it a name you’ll recognize. You can review the settings before applying them.</p>}
          {devices.length > 0 && (
            <form className="wizard-fields usb-selection" onSubmit={event => {
              event.preventDefault()
              if (selection.length && !busy) { setStep('review'); setMessage('') }
            }}>
              {multiple ? <fieldset>
                <legend>USB devices</legend>
                {devices.some(device => device.id.length > 9) && <p className="field-help">Use the USB port to tell matching models apart. NUT identifies each UPS by serial number.</p>}
                {devices.map((device, index) => {
                  const checked = selected.includes(device.id)
                  return <div className="usb-option" key={device.id}>
                    <label className="import-device">
                      <Check checked={checked} disabled={!checked && selected.length >= maxDevices}
                        onCheckedChange={() => setSelected(checked ? selected.filter(id => id !== device.id) : [...selected, device.id])} />
                      {device.label}
                    </label>
                    {checked && displayNameField(device, index)}
                  </div>
                })}
              </fieldset> : <>
                <label htmlFor="usb-device">USB device</label>
                <Choice id="usb-device" value={selected[0] ?? ''} onValueChange={value => setSelected([value])}>
                  <Option value={devices[0].id}>{devices[0].label}</Option>
                </Choice>
                {displayNameField(devices[0], 0)}
              </>}
              <small id="setup-name-help">Leave a name blank to use the generated NUT identifier.</small>
              <DateTimeSettings setup />
              <div className="action-row">
                <Button type="submit" className="action" disabled={!selection.length || busy}>Review setup</Button>
                <Button type="button" className="secondary-action" disabled={busy} onClick={() => void scan()}>Scan again</Button>
              </div>
            </form>
          )}
          {!devices.length && <>
            <DateTimeSettings setup />
            <Button type="button" className="action" disabled={busy} onClick={() => void scan()}>Scan again</Button>
          </>}
        </>
      )}
      {step === 'review' && (
        <>
          <h3>Review changes</h3>
          {group && <p>These {selection.length} UPS devices share one setup. Start over will remove them together.</p>}
          {selection.map(device => <dl key={device.id} className="wizard-summary usb-review">
            <dt>Display name</dt><dd>{nameFor(device.id) || 'Use the generated NUT identifier'}</dd>
            <dt>USB device</dt><dd>{device.label}</dd>
            <dt>Driver</dt><dd>{device.driver === 'nutdrv_qx' ? 'USB Qx (nutdrv_qx)' : 'USB HID (usbhid-ups)'}</dd>
          </dl>)}
          <dl className="wizard-summary">
            <dt>NUT identifier</dt><dd>Assigned during setup</dd>
            <dt>Setup type</dt><dd>Local monitoring through NUT</dd>
          </dl>
          <p className="caution">Applying setup changes the local NUT configuration. PowerAcorn backs it up and checks readings from each UPS. If any check fails, PowerAcorn attempts to restore the backup. USB setup alone does not enable server protection.</p>
          <Help title="NUT identifiers">
            <p>It’s the device name that Network UPS Tools (NUT) and its clients use. PowerAcorn assigns it during setup. You can change the display name later without changing the identifier.</p>
          </Help>
          <div className="action-row">
            <Button type="button" className="action" disabled={applying} onClick={() => void apply()}>
              {applying ? 'Setting up UPS…' : 'Apply setup'}
            </Button>
            <Button variant="ghost" type="button" className="secondary-action" disabled={applying}
              onClick={() => { setStep('select'); setMessage(''); if (error) void scan() }}>Back</Button>
          </div>
        </>
      )}
      {step !== 'done' && <USBPermissions device={group ? undefined : selected[0]} expanded={step === 'review' && driverFailed} />}
      {step === 'done' && identifiers.length > 0 && <>
        <dl className="wizard-summary">{identifiers.map((id, index) => <div key={id}>
          <dt>{group ? nameFor(selection[index].id) || selection[index].label : 'NUT identifier'}</dt>
          <dd><code translate="no">{id}</code></dd>
        </div>)}</dl>
      </>}
      <div className="action-row">
        {step === 'done' && identifiers.length > 0 && <ShutdownNextStep onShutdown={onShutdown} />}
        <Button variant="ghost" type="button" className="secondary-action" disabled={applying} onClick={onClose}>
          {step === 'done' ? 'View UPS monitor' : 'Close setup'}
        </Button>
      </div>
    </section>
  )
}
