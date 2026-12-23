import { Button, TextField } from '@radix-ui/themes'
import { Check, Choice, Option } from './Fields'
import Secondary from './Secondary'
import { useState, type FormEvent } from 'react'
import EditDialog from './EditDialog'
import Help from './Help'

import SSHPassword from './SSHPassword'
import StepForm from './StepForm'
import SSHFields, { CommandFields } from './SSHFields'
import { input, without, type SettingsEditor } from './operations'
import { displayName, type useTelemetry } from './telemetry'

import { DeviceList, ThresholdFields, thresholdFor, thresholdFrom } from './DeviceShutdown'

function policyTargets(policy: {target: string; additional?: string[]}) {
  return [policy.target, ...policy.additional ?? []]
}

function withoutDevice<T extends { target: string; additional?: string[] }>(plans: Record<string, T>, name: string) {
  return Object.fromEntries(Object.entries(plans).filter(([, plan]) => !policyTargets(plan).includes(name)))
}

export function ProtectedDevices({ settings, save, busy, names, ids, error, revision, clearFeedback, telemetry }: SettingsEditor & { ids: string[]; revision: string; telemetry: ReturnType<typeof useTelemetry> }) {
  const [selected, setSelected] = useState<string | null>(null)
  const [powerSource, setPowerSource] = useState('')
  const [formError, setFormError] = useState('')
  const [adapter, setAdapter] = useState<'native-nut' | 'ssh'>('native-nut')

  const [sharing, setSharing] = useState<string>()
  const [credentialRevision, refreshCredentials] = useState(0)
  const [removing, setRemoving] = useState(false)
  const [firstUse, setFirstUse] = useState('')
  const [address, setAddress] = useState('')
  const configuringSSH = adapter === 'ssh'
  const record = selected && Object.hasOwn(settings.devices, selected) ? settings.devices[selected] : undefined
  const referenced = record && [...Object.values(settings.shutdown), ...Object.values(settings.recovery)].some(draft => policyTargets(draft).includes(selected ?? ''))

  const [enabled, setEnabled] = useState(false)
  const [networkChoice, setNetworkChoice] = useState<boolean>()
  const [networkPreset, setNetworkPreset] = useState(false)
  const router = networkChoice ?? networkPreset
  const [command, setCommand] = useState('')
  const [loginChanged, setLoginChanged] = useState(false)
  const moving = enabled && configuringSSH && loginChanged
  const confirm = moving || (enabled && record?.ssh && command.trim() && (record.ssh.shutdown !== command.trim() || record.address !== address.trim()))

  function edit(name: string, on = false) {
    clearFeedback()
    setFormError('')
    const saved = Object.hasOwn(settings.devices, name) ? settings.devices[name] : undefined

    setFirstUse('')
    setEnabled(on)
    setLoginChanged(false)
    setCommand(saved?.ssh?.shutdown ?? '')
    setNetworkChoice(saved?.router)
    setNetworkPreset(false)
    setAddress(saved?.address ?? '')
    setPowerSource(saved?.ups ?? ids[0])
    setAdapter(saved?.adapter ?? 'native-nut')

    setSelected(name)
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const fields = new FormData(event.currentTarget)
    const name = input(fields, 'name')
    if (!name || (name !== selected && Object.hasOwn(settings.devices, name))) {
      setFormError(name ? 'A device already uses this name.' : 'Enter a device name.')
      return
    }
    setFormError('')
    const ssh = adapter === 'ssh' ? {
      ip: input(fields, 'ssh-ip'), port: Number(input(fields, 'ssh-port')), user: input(fields, 'ssh-user'),
      guide: input(fields, 'ssh-guide') || undefined,
      fingerprint: input(fields, 'ssh-fingerprint'), shutdown: input(fields, 'ssh-shutdown'),
    } : undefined
    const password = fields.get('edit-password')
    const sshPassword = fields.get('edit-ssh-password')
    for (const field of event.currentTarget.querySelectorAll<HTMLInputElement>('input[type="password"]')) field.value = ''
    const threshold = ssh ? thresholdFrom(fields) : undefined
    const devices = selected ? without(settings.devices, selected) : settings.devices
    const retarget = <T extends { target: string; additional?: string[] }>(policies: Record<string, T>) => Object.fromEntries(
      Object.entries(policies).filter(([, policy]) => powerSource === record?.ups || !policyTargets(policy).includes(selected ?? '')).map(([ups, policy]) => [ups, {
        ...policy, target: policy.target === selected ? name : policy.target,
        additional: policy.additional?.map(item => item === selected ? name : item),
      }]),
    )
    const receipt = `Device saved for ${name}.`
    const changed = await save({
      ...settings,
      devices: { ...devices, [name]: { adapter, ups: powerSource, address: input(fields, 'address'), ssh, threshold, router: ssh ? router : undefined } },
      shutdown: retarget(settings.shutdown),
      recovery: retarget(settings.recovery),
    }, receipt, ssh || record?.ssh ? {
      from: selected ?? '', to: name, password: password ? String(password) : undefined,
      sshPassword: sshPassword ? String(sshPassword) : undefined,
      expected: input(fields, 'credential-revision') || undefined,
    } : undefined)
    if (changed) {
      if (ssh && !record?.ssh?.fingerprint) setFirstUse(name)
      setSelected(null)
    }
  }

  return <>
    <section className="devices management" aria-labelledby="device-mappings-heading">
      <div className="records-heading">
        <h2 id="device-mappings-heading">Devices powered by a UPS</h2>
        <Button type="button" className="action" onClick={() => edit('')} disabled={busy || ids.length === 0}>Add device</Button>
      </div>
      {firstUse && settings.devices[firstUse]?.ssh?.fingerprint && <p className="table-description" role="status">
        Saved SSH fingerprint for {firstUse} · <code className="ssh-account">{settings.devices[firstUse].ssh.fingerprint}</code>
      </p>}
      <DeviceList key={credentialRevision} telemetry={telemetry} settings={settings} names={names} revision={revision}
        edit={edit} busy={busy} share={setSharing} />
      <p className="device-return">To restart automatically, enable “Turn on when power returns” on each device.</p>
    </section>
    {sharing && <Secondary ups={sharing} close={() => setSharing(undefined)} />}
    {selected !== null && <EditDialog title={record ? 'Edit device' : 'Add device'} close={() => setSelected(null)} busy={busy || removing}>
      <StepForm busy={busy || removing} onSubmit={submit} error={formError || error} steps={[
        { title: 'Device and power', fields: <>
        <label htmlFor="mapping-name">Device name</label>
        <TextField.Root required maxLength={64} name="name" id="mapping-name" defaultValue={record ? selected : ''} />
        {enabled && <small>Shutdown stays on when you rename this device or adjust the threshold.</small>}
        <label htmlFor="mapping-address">Host name or IP address</label>
        <TextField.Root required maxLength={253} name="address" id="mapping-address" value={address} onChange={e => setAddress(e.target.value)}
          spellCheck={false} autoCapitalize="none" autoComplete="off" />
        {record?.ssh && address.trim() !== record.address && <small>This address identifies the device in the list. Review the SSH IP address in the next step.</small>}
        <label htmlFor="mapping-ups">Power source UPS</label>
        <Choice id="mapping-ups" name="ups" value={powerSource}
          onValueChange={setPowerSource}
          aria-describedby={referenced ? 'mapping-ups-help' : undefined}>
          {!ids.includes(powerSource) && <Option value={powerSource}>{displayName(powerSource, names)} (last seen)</Option>}
          {ids.map(id => <Option value={id} key={id}>{displayName(id, names)}</Option>)}
        </Choice>
        {referenced && <small id="mapping-ups-help">Changing the UPS removes this device’s older plans.</small>}
        <label htmlFor="mapping-adapter">Connection method</label>
        <Choice id="mapping-adapter" name="adapter" value={adapter}
          onValueChange={value => setAdapter(value === 'ssh' ? 'ssh' : 'native-nut')} aria-describedby="mapping-adapter-help">
          <Option value="native-nut">Its own NUT client</Option><Option value="ssh">SSH</Option>
        </Choice>
        <small id="mapping-adapter-help">Choose SSH to sign in to the device. If it already uses Native NUT to shut itself down, choose <strong>Its own NUT client</strong>.</small>
        {adapter === 'native-nut' && <Help title="Connect a native NUT secondary">
          <p>Mapping a device records its power source. The remote device needs its own NUT monitor and a separate secondary account on a trusted NUT server.</p>
          <p>Verify the server, network protection and power outlet before using the UPS identifier <code>{powerSource}</code>. Keep the primary password on the primary host. After saving, open NUT sharing to configure this server. The client must accept a custom name and credentials.</p>
        </Help>}
        </> },
        ...configuringSSH ? [
          { title: 'SSH connection', fields: <>
            <SSHFields settings={record?.ssh} address={address.trim()} onLoginChange={setLoginChanged} />
            <SSHPassword name={selected} revision={revision} pinned={!!record?.ssh?.fingerprint} changed={loginChanged}
              busy={busy || removing} removing={setRemoving} removed={() => { setEnabled(false); refreshCredentials(n => n + 1) }} />
          </> },
          { title: 'Shutdown command and timing', fields: <>
            <CommandFields settings={record?.ssh} onPreset={setNetworkPreset} onChange={setCommand} />
            <label className="check-label"><Check checked={router} onCheckedChange={setNetworkChoice} /> This device provides the network</label>
            <small>Choose this for a router or switch that PowerAcorn needs to reach other devices. Check Preview for timing conflicts.</small>
            <ThresholdFields value={thresholdFor(settings, selected)} later={!record?.threshold && !referenced && router} />
            {enabled && !command.trim() && <p className="caution">Clearing the command turns shutdown off.</p>}
            {confirm && <>
              <label htmlFor="edit-password">Administrator password</label>
              <TextField.Root type="password" name="edit-password" id="edit-password" required maxLength={256} autoComplete="current-password" />
              <small>Confirm changes to the address, login or command.</small>
            </>}
          </> },
        ] : [],
      ]} actions={<Button type="submit" className="action" disabled={busy || removing}>{busy ? 'Saving…' : 'Save device'}</Button>} />
      {record && <Help title="Remove this device">
        <p>Remove {selected} from PowerAcorn’s device list.</p>
        {record.ssh && <p>If you saved a password, remove it in the SSH connection step first.</p>}
        <Button type="button" className="action destructive" disabled={busy || removing} onClick={() => {
          if (selected) void save({ ...settings, devices: without(settings.devices, selected),
            shutdown: withoutDevice(settings.shutdown, selected), recovery: withoutDevice(settings.recovery, selected) }, `Device removed for ${selected}.`).then(saved => { if (saved) setSelected(null) })
        }}>Remove device</Button>
      </Help>}
    </EditDialog>}
  </>
}
