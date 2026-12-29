import { Button, TextField } from '@radix-ui/themes'
import { Check, Choice, Option } from './Fields'
import Secondary from './Secondary'
import { useState, type FormEvent } from 'react'
import EditDialog from './EditDialog'
import Help from './Help'

import { useSSHLoginStep } from './SSHLoginStep'
import SSHPassword, { type PasswordEntry } from './SSHPassword'
import StepForm from './StepForm'
import SSHFields, { CommandFields, GuideChoice, guideFor, PrepareSSH, WindowsWarning, type Guide } from './SSHFields'
import { input, without, type SettingsEditor } from './operations'
import { displayName, type useTelemetry } from './telemetry'

import { ThresholdFields, thresholdFrom } from './ShutdownTiming'
import { condition, DeviceList, nutClientLabel, thresholdFor } from './DeviceShutdown'

// Match the private IPv4 and unique-local IPv6 destinations accepted by SSH.
function localIP(ip: string) {
  if (/^f[cd][0-9a-f]{2}:[0-9a-f:.]+$/i.test(ip)) {
    try { return !!new URL('http://[' + ip + ']/').hostname } catch { return false }
  }
  return /^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/.test(ip) &&
    ip.split('.').length === 4 && ip.split('.').every(n => /^(0|[1-9]\d{0,2})$/.test(n) && Number(n) <= 255)
}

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
  const [adapter, setAdapter] = useState<'native-nut' | 'ssh'>('ssh')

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
  const [preset, setPreset] = useState(() => guideFor())
  const [customized, setCustomized] = useState(false)
  const [review, setReview] = useState({ name: '', login: '', timing: '' })
  const creating = configuringSSH && !record?.ssh
  const [command, setCommand] = useState('')
  const [accountChanged, setAccountChanged] = useState(false)
  const loginChanged = accountChanged || (!!record?.ssh && record.ssh.ip !== address.trim())
  const invalidIP = configuringSSH && !!address && !localIP(address.trim())
  const [showPasswords, setShowPasswords] = useState(false)
  const [entry, setEntry] = useState<PasswordEntry>('empty')
  const [savedRevision, setSavedRevision] = useState('')
  const keep = loginChanged ? '' : savedRevision
  const login = useSSHLoginStep(selected ?? '', revision)
  const verify = creating || entry !== 'empty'
  const passwordReady = verify ? entry === 'match' : !!keep
  const moving = enabled && configuringSSH && loginChanged
  const confirm = moving || (enabled && record?.ssh && command.trim() && record.ssh.shutdown !== command.trim())

  function chooseGuide(choice: Guide) {
    setPreset(choice)
    setNetworkPreset(choice.label === 'Ubiquiti UniFi OS console')
    if (!customized || !command) {
      setCommand(choice.command)
      setCustomized(false)
    }
  }

  function edit(name: string, on = false) {
    clearFeedback()
    setFormError('')
    const saved = Object.hasOwn(settings.devices, name) ? settings.devices[name] : undefined

    login.reset()
    setShowPasswords(false)
    setEntry('empty')
    setSavedRevision('')
    setFirstUse('')
    setEnabled(on)
    setAccountChanged(false)
    setPreset(guideFor(saved?.ssh))
    setCustomized(!!saved?.ssh?.shutdown)
    setCommand(saved?.ssh?.shutdown ?? '')
    setNetworkChoice(saved?.router)
    setNetworkPreset(false)
    setAddress(saved?.ssh?.ip ?? saved?.address ?? '')
    setPowerSource(saved?.ups ?? ids[0])
    setAdapter(saved?.adapter ?? 'ssh')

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
      ip: input(fields, 'address'), port: Number(input(fields, 'ssh-port')), user: input(fields, 'ssh-user'),
      guide: input(fields, 'ssh-guide') || undefined,
      fingerprint: verify ? login.check?.fingerprint ?? '' : input(fields, 'ssh-fingerprint'),
      shutdown: input(fields, 'ssh-shutdown'),
    } : undefined
    const password = fields.get('edit-password')
    const sshPassword = fields.get('edit-ssh-password')
    const admin = event.currentTarget.querySelector<HTMLInputElement>('#edit-password')
    if (admin) admin.value = ''
    const threshold = ssh ? thresholdFrom(fields) : undefined
    const devices = selected ? without(settings.devices, selected) : settings.devices
    const retarget = <T extends { target: string; additional?: string[] }>(policies: Record<string, T>) => Object.fromEntries(
      Object.entries(policies).filter(([, policy]) => powerSource === record?.ups || !policyTargets(policy).includes(selected ?? '')).map(([ups, policy]) => [ups, {
        ...policy, target: policy.target === selected ? name : policy.target,
        additional: policy.additional?.map(item => item === selected ? name : item),
      }]),
    )
    const receipt = `Device saved for ${name}.`
    // Earlier builds stored a separate display address. Preserve it on unrelated edits.
    const displayAddress = ssh && record?.ssh?.ip === ssh.ip ? record.address : input(fields, 'address')
    const changed = await save({
      ...settings,
      devices: { ...devices, [name]: { adapter, ups: powerSource, address: displayAddress, ssh, threshold, router: ssh ? router : undefined } },
      shutdown: retarget(settings.shutdown),
      recovery: retarget(settings.recovery),
    }, receipt, ssh || record?.ssh ? {
      from: selected ?? '', to: name, password: password ? String(password) : undefined,
      sshPassword: sshPassword ? String(sshPassword) : undefined,
      loginCheck: sshPassword ? login.check?.receipt : undefined,
      expected: input(fields, 'credential-revision') || undefined,
    } : undefined)
    if (changed) {
      if (ssh && !record?.ssh?.fingerprint) setFirstUse(name)
      login.reset()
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
      <p className="device-return">For automatic restarts, look for “Turn on when power returns” or “Restore on AC Power Loss” in the device’s power settings.</p>
    </section>
    {sharing && <Secondary ups={sharing} close={() => setSharing(undefined)} />}
    {selected !== null && <EditDialog title={record ? 'Edit device' : 'Add device'} close={() => { login.reset(); setSelected(null) }} busy={busy || removing}>
      <StepForm onBack={() => { setShowPasswords(false); login.clearReview() }} onAdvance={form => {
        setShowPasswords(false)
        if (!creating) return
        const fields = new FormData(form)
        setReview({
          name: input(fields, 'name'),
          login: input(fields, 'ssh-user') + '@' + input(fields, 'address') + ' · Port ' + input(fields, 'ssh-port'),
          timing: condition(thresholdFrom(fields)),
        })
      }} busy={busy || removing || login.pending} onSubmit={submit} error={formError || error} steps={[
        { title: 'Device details', blocked: invalidIP, fields: <>
        <label htmlFor="mapping-name">Device name</label>
        <TextField.Root required maxLength={64} name="name" id="mapping-name" placeholder="Office NAS" defaultValue={record ? selected : ''} />
        {enabled && <small>Shutdown stays on when you rename this device or adjust the threshold.</small>}
        <label htmlFor="mapping-address">{configuringSSH ? 'Device IP address' : 'Host name or IP address'}</label>
        <TextField.Root required maxLength={configuringSSH ? 39 : 253} name="address" id="mapping-address" placeholder="192.168.1.20"
          aria-describedby="mapping-ip-help" aria-invalid={invalidIP} value={address} onChange={e => setAddress(e.target.value)}
          spellCheck={false} autoCapitalize="none" autoComplete="off" />
        <small id="mapping-ip-help" className={invalidIP ? 'feedback-error' : undefined}>
          {configuringSSH ? 'Use a local IP address like 192.168.1.20 or fd12::20. Find it in your router’s device list.' :
            'Check the device’s network settings or your router’s list of connected devices.'}
        </small>
        {configuringSSH && record?.ssh && record.address !== record.ssh.ip &&
          <small>Previously listed as {record.address}. The saved SSH address is {record.ssh.ip}.</small>}
        <label htmlFor="mapping-ups">Which UPS powers this device?</label>
        <Choice id="mapping-ups" name="ups" value={powerSource}
          onValueChange={setPowerSource}
          aria-describedby={referenced ? 'mapping-ups-help' : undefined}>
          {!ids.includes(powerSource) && <Option value={powerSource}>{displayName(powerSource, names)} (last seen)</Option>}
          {ids.map(id => <Option value={id} key={id}>{displayName(id, names)}</Option>)}
        </Choice>
        {referenced && <small id="mapping-ups-help">Changing the UPS removes this device from its previous shutdown and restart plans.</small>}
        <label htmlFor="mapping-adapter">Connection method</label>
        <Choice id="mapping-adapter" name="adapter" value={adapter}
          onValueChange={value => {
            setEntry('empty')
            setSavedRevision('')
            setAccountChanged(false)
            setAdapter(value === 'ssh' ? 'ssh' : 'native-nut')
          }} aria-describedby="mapping-adapter-help">
          <Option value="ssh">SSH</Option>
          <Option value="native-nut">{nutClientLabel}</Option>
        </Choice>
        <small id="mapping-adapter-help">{configuringSSH ?
          'SSH lets PowerAcorn shut down this device.' :
          'The device uses Network UPS Tools (NUT) to decide when to shut down. Saving here only records which UPS powers it.'}</small>
        {creating && <GuideChoice preset={preset} choose={chooseGuide} />}
        {!configuringSSH && <Help title="How do I connect this device to the UPS?">
          <p>Check the device’s power settings for a network UPS or NUT client option. If it’s already connected, check that it shows the correct UPS and shutdown time.</p>
          <p>To share <strong>{displayName(powerSource, names)}</strong> from this server, save the device and open <strong>NUT sharing</strong>. Follow the instructions to set up a separate login for the device. If it can’t use a network UPS, choose SSH instead.</p>
        </Help>}
        </> },
        ...configuringSSH ? [
          { title: 'SSH connection', blocked: !passwordReady, onNext: verify ? login.test : undefined, fields: <>
            <Help key={preset.label} expanded={creating}
              title={preset.command ? 'Set up SSH on ' + preset.label : 'Set up SSH on your device'}>
              <PrepareSSH preset={preset} />
            </Help>
            <small>Device IP address · <strong>{address.trim()}</strong>. Choose Back to change the IP address.</small>
            <SSHFields settings={record?.ssh} onLoginChange={setAccountChanged} />
            <SSHPassword visible={showPasswords} onVisibilityChange={setShowPasswords}
              entry={entry} onEntry={setEntry} keep={keep} onSaved={setSavedRevision}
              name={selected} revision={revision} pinned={!!record?.ssh?.fingerprint}
              busy={busy || removing} removing={setRemoving} removed={() => { setEnabled(false); refreshCredentials(n => n + 1) }} />
          </> },
          ...verify ? [login.step] : [],
          { title: 'Shutdown command and timing', onNext: creating ? login.review : undefined, fields: <>
            {!creating && <GuideChoice preset={preset} choose={chooseGuide} />}
            <CommandFields command={command} preset={preset} setCommand={value => { setCommand(value); setCustomized(true) }} />
            <label className="check-label"><Check checked={router} onCheckedChange={setNetworkChoice} /> This device provides the network</label>
            <small>Select this for a router or switch that connects PowerAcorn to other devices. Choose a later shutdown for this device. If both limits are reached together, the others get a two-second head start.</small>
            <ThresholdFields key={powerSource} telemetry={telemetry} ups={powerSource} value={thresholdFor(settings, selected)} creating={creating && !record?.threshold && !referenced} router={router} />
            {creating && command.trim() && <small>Next checks permissions over SSH. It won’t shut down the device.</small>}
            {enabled && !command.trim() && <p className="caution">Clearing the command turns shutdown off.</p>}
            {confirm && <>
              <label htmlFor="edit-password">Administrator password</label>
              <TextField.Root type="password" name="edit-password" id="edit-password" required maxLength={256} autoComplete="current-password" />
              <small>Enter your PowerAcorn password to confirm the new address, account or command.</small>
            </>}
          </> },
          ...creating ? [{ title: 'Review and save', blocked: login.blocked, fields: <>
            <div className="live-plan">
              <strong>{review.name} · {displayName(powerSource, names)}</strong>
              <p>{review.login}</p>
              {command.trim() ? <><code>{command}</code><p>{review.timing}</p></> : <p>No shutdown command set.</p>}
            </div>
            <small>Saving encrypts the password. Automatic shutdown stays off.</small>
            {command.trim() && <small>After saving, use Test shutdown only when it’s safe to turn off this device.</small>}
            {command.trim() ? login.reviewFields : <p>Add a shutdown command before you turn on automatic shutdown.</p>}
            <WindowsWarning command={command} />
            {router && <p className="caution">Shutting down this device can cut off the network. Set it to shut down last.</p>}
          </> }] : [],
        ] : [],
      ]} actions={<Button type="submit" className="action" disabled={busy || removing || login.pending || (creating && login.blocked)}>{busy ? 'Saving…' : 'Save device'}</Button>} />
      {record && <Help title="Remove this device">
        <p>Remove {selected} and turn off its automatic shutdown? Event history will stay available.</p>
        {record.ssh && <p>PowerAcorn will delete the saved password and old SSH keys unless another device uses this login. This won’t change the device itself.</p>}
        <Button type="button" className="action destructive" disabled={busy || removing || login.pending} onClick={() => {
          if (selected) void save({ ...settings, devices: without(settings.devices, selected),
            shutdown: withoutDevice(settings.shutdown, selected), recovery: withoutDevice(settings.recovery, selected) }, `Removed ${selected}.`, { from: selected, remove: true }).then(saved => {
              if (saved) { login.reset(); setSelected(null) }
              else refreshCredentials(n => n + 1)
            })
        }}>Remove device</Button>
      </Help>}
    </EditDialog>}
  </>
}
