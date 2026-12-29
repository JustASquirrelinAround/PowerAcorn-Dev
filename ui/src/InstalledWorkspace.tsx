import { Badge, Button, TextField } from '@radix-ui/themes'
import Confirmation from './Confirmation'
import { BatteryEditor, BatteryHelp, batteryCells } from './BatteryHealth'
import { useOperations } from './operations'
import DriverCapabilities from './DriverCapabilities'
import USBChanges, { DriverEditor } from './USBChanges'
import ForgetUPS from './ForgetUPS'
import SecurityActivity from './SecurityActivity'
import { useEffect, useState, type FormEvent } from 'react'
import type { InventoryDevice } from './NUTImport'
import EditDialog from './EditDialog'
import RecordTable from './RecordTable'
import UPSMenu from './UPSMenu'
import { apiRequest, jsonBody, requestMessage } from './api'
import AdministratorSessions from './AdministratorSessions'
import { displayName, powerLabel, type UPSNames, type useTelemetry } from './telemetry'

type Telemetry = ReturnType<typeof useTelemetry>
const nameFailure = 'Could not confirm the display name change. Reopen UPS devices to check the saved name before retrying.'

function NameEditor({ id, current, initialName, close, onSaved }: {
  id: string; current: boolean; initialName: string; close: () => void;
  onSaved: (id: string, name: string) => void
}) {
  const [draft, setDraft] = useState<string>()
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const value = draft ?? initialName

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (saving || !current) return
    const name = value.trim()
    setSaving(true)
    setError('')
    try {
      await apiRequest('/api/v1/ups-names', nameFailure, { method: 'POST', body: new URLSearchParams({ id, name }) })
      onSaved(id, name)
    } catch (failure) {
      setError(requestMessage(failure, nameFailure))
    } finally {
      setSaving(false)
    }
  }

  return <EditDialog title="Edit display name" busy={saving} close={close}>
    <p>NUT identifier <code translate="no">{id}</code></p>
    <form className="name-editor" onSubmit={event => void save(event)}>
    <label htmlFor="display-name">UPS display name</label>
    <TextField.Root id="display-name" name="name" value={value} maxLength={64} autoComplete="off" placeholder={id}
      aria-describedby="display-name-help" disabled={saving} onChange={event => setDraft(event.currentTarget.value)} />
    <small id="display-name-help">Leave blank to show the NUT identifier. Changing this name only affects PowerAcorn.</small>
    {!current && <p role="status">Wait for current UPS readings before saving.</p>}
    <Button type="submit" className="action" disabled={saving || !current}>{saving ? 'Saving…' : 'Save display name'}</Button>
    {error && <p className="feedback-error" role="alert">{error}</p>}
    </form>
  </EditDialog>
}

export function UPSDevices({ telemetry, names, namesError, inventory, inventoryError, onInventory, onSaved, onSetup, onReload }: {
  telemetry: Telemetry; names: UPSNames; namesError: boolean;
  inventory: InventoryDevice[]; inventoryError: boolean; onInventory: (records: InventoryDevice[]) => void;
  onSaved: (id: string, name: string) => void; onSetup: () => void; onReload: () => void
}) {
  const [selected, setSelected] = useState('')
  const [driver, setDriver] = useState('')
  const [removeUSB, setRemoveUSB] = useState('')
  const [usbMessage, setUSBMessage] = useState('')
  const [inspect, setInspect] = useState('')
  const [removing, setRemoving] = useState<InventoryDevice>()
  const [removed, setRemoved] = useState(false)
  const [nameSaved, setNameSaved] = useState(false)
  const { connection, snapshot, lastDeviceIDs } = telemetry
  const [battery, setBattery] = useState('')
  const records = useOperations()
  const settings = records.current?.settings
  const busy = records.loading || records.saving
  const current = connection === 'connected' && snapshot?.quality === 'fresh'
  const devices = current ? snapshot.devices : []
  const live = new Map(devices.map(item => [item.id, item]))
  const saved = new Map(inventory.map(item => [item.id, item]))
  const ids = new Set([...live.keys(), ...saved.keys(), ...lastDeviceIDs, ...Object.keys(settings?.batteries ?? {}),
    ...Object.values(settings?.devices ?? {}).map(device => device.ups)])

  return <>
    <div className="heading"><h1>UPS devices</h1>
      <Button type="button" className="action" onClick={onSetup}>Add a UPS</Button>
    </div>
    {records.error && !battery && <div className="operation-feedback">
      <p role="alert" className="feedback-error">{records.error}</p>
      <Button variant="ghost" className="text-action" disabled={busy} onClick={records.reload}>Reload settings</Button>
    </div>}
    {records.message && <Confirmation>{records.message}</Confirmation>}
    {battery && settings && <BatteryEditor key={battery} ups={battery} settings={settings} busy={busy} names={names}
      save={records.save} error={records.error} close={() => setBattery('')}
      current={live.has(battery) && !live.get(battery)?.quality} />}
    {usbMessage && <Confirmation>{usbMessage}</Confirmation>}
    {driver && <DriverEditor id={driver} name={displayName(driver, names)} close={() => setDriver('')}
      saved={message => { setDriver(''); setUSBMessage(message); onReload() }} />}
    {removeUSB && <USBChanges names={names} initialRemove={removeUSB} close={() => setRemoveUSB('')}
      saved={message => { setRemoveUSB(''); setUSBMessage(message); onReload() }} />}
    {inspect && <DriverCapabilities device={live.get(inspect)?.quality ? undefined : live.get(inspect)} id={inspect} name={displayName(inspect, names)} close={() => setInspect('')} />}
    {removed && <Confirmation>Saved hardware details removed. Live devices remain visible.</Confirmation>}
    {removing && <ForgetUPS device={removing} name={displayName(removing.id, names)} close={() => setRemoving(undefined)}
      removed={records => { onInventory(records); setRemoving(undefined); setRemoved(true) }} />}
    {nameSaved && <Confirmation>Display name saved.</Confirmation>}
    {(namesError || inventoryError) && <div className="operation-feedback">
      <p role="alert" className="feedback-error">{namesError && inventoryError ? 'Could not load saved devices or display names.' :
        namesError ? 'Could not load saved display names.' : 'Could not load saved devices.'}</p>
      <Button variant="ghost" className="text-action" type="button" onClick={onReload}>Retry saved devices</Button>
    </div>}
    {ids.size > 0 ? (
      <section className="devices management battery-records" aria-labelledby="inventory-heading">
        <h2 id="inventory-heading">Power and battery health</h2>
        <RecordTable heading="inventory-heading" columns={['UPS', 'Power state', 'Charge', 'Last self-test', 'Installed', 'Replace battery by', 'Actions']} rows={Array.from(ids, id => {
          const item = live.get(id)
          const record = saved.get(id)
          const model = item?.details?.['ups.model'] ?? saved.get(id)?.model
          const name = displayName(id, names)
          return { id, cells: [
            <>{name}
            {name !== id && <code translate="no">{id}</code>}
            {model && <small className="inventory-model">{model}</small>}
            {item?.remote ? <small className="inventory-model">Remote NUT · Mutual TLS</small> :
              !record && !inventoryError && <small className="inventory-model">Only visible while connected</small>}</>,
            <Badge>{item ? powerLabel(item) : current ? 'Not reported by NUT' : 'Readings unavailable'}</Badge>,
            ...batteryCells(item?.quality ? undefined : item, settings?.batteries[id], settings ? '' : records.loading ? 'Loading…' : 'Unavailable'),
            <div className="device-tools">
              <UPSMenu name={name === id ? id : `${name} (${id})`}
                rename={item && !item.quality ? () => { setRemoved(false); setNameSaved(false); setSelected(id) } : undefined}
                dates={!busy && settings ? () => { records.clearFeedback(); setBattery(id) } : undefined}
                driver={item && !item.remote && !item.quality ? () => { setUSBMessage(''); setDriver(id) } : undefined}
                features={item && !item.remote && !item.quality ? () => setInspect(id) : undefined}
                forget={record ? () => { setNameSaved(false); setRemoved(false); setRemoving(record) } : undefined} />
              {item && !item.remote && <Button type="button" className="secondary-action remove-ups" aria-label={`Remove ${name} from NUT`}
                onClick={() => { setUSBMessage(''); setRemoveUSB(id) }}>Remove</Button>}
            </div>,
          ] }
        })} />
        <BatteryHelp />
      </section>
    ) : <section className="notice ups-setup">
      <h2>{current ? 'No UPS devices found' : 'Waiting for current UPS readings'}</h2>
      <p>Check the connection on the UPS monitor.</p>
    </section>}
    {selected && <NameEditor key={selected} id={selected} current={live.has(selected) && !live.get(selected)?.quality}
      initialName={Object.hasOwn(names, selected) ? names[selected] : ''}
      close={() => setSelected('')} onSaved={(id, name) => {
        onSaved(id, name)
        setNameSaved(true)
        setSelected('')
      }} />}
  </>
}

export function Access() {
  const [open, setOpen] = useState(false)
  const endpoint = '/api/v1/access/password'
  const failureMessage = 'Could not confirm the password change. Check which password works on the sign-in page before trying again.'
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  async function changePassword(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (saving) return
    const form = event.currentTarget
    const values = new FormData(form)
    const current = values.get('current')
    const next = values.get('next')
    const confirmation = values.get('confirmation')
    if (next !== confirmation) {
      setError('The new passwords don’t match.')
      form.querySelector<HTMLInputElement>('#confirm-password')?.focus()
      return
    }
    setError('')
    setSaving(true)
    try {
      const response = await apiRequest(endpoint, failureMessage, jsonBody({ current, next, confirmation }))
      if (response.status !== 204) throw new Error('Unexpected password change response')
      form.reset()
      window.location.replace('/sign-in')
    } catch (failure) {
      setError(requestMessage(failure, failureMessage))
      setSaving(false)
    }
  }

  return <>
    <div className="heading"><h1>Password and sign-ins</h1></div>
    <AdministratorSessions />
    <SecurityActivity />
    <section className="notice ups-setup account-password" aria-labelledby="password-heading">
      <h2 id="password-heading">Change administrator password</h2>
      <p>Changing the password signs out all browsers. Sign in again with the new password.</p>
      <p>You’ll also need your password to enable or test shutdown, change an active device’s address, login or command, restore settings, manage API tokens or remove a USB UPS.</p>
      <Button className="action" onClick={() => setOpen(true)}>Change password</Button>
      {open && <EditDialog title="Change password" busy={saving} close={() => { setOpen(false); setError('') }}>
        <form className="name-editor" method="post" action={endpoint} onSubmit={changePassword}>
          <label htmlFor="current-password">Current password</label>
          <TextField.Root id="current-password" name="current" type="password" required maxLength={256} autoComplete="current-password" />
          <label htmlFor="new-password">New password</label>
          <TextField.Root id="new-password" name="next" type="password" required maxLength={256} autoComplete="new-password"
            aria-describedby="new-password-help" />
          <small id="new-password-help">Choose at least 12 characters, including a non-space character. The limit is 256 bytes. Some characters use several bytes.</small>
          <label htmlFor="confirm-password">Confirm new password</label>
          <TextField.Root id="confirm-password" name="confirmation" type="password" required maxLength={256} autoComplete="new-password" />
          {error && <p className="feedback-error" role="alert">{error}</p>}
          <Button type="submit" className="action" disabled={saving}>{saving ? 'Saving password…' : 'Save new password'}</Button>
        </form>
      </EditDialog>}
    </section>
  </>
}
