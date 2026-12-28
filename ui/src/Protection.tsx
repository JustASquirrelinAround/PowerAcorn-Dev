import { Button, TextField } from '@radix-ui/themes'
import { Check, Choice, Option } from './Fields'
import Secondary from './Secondary'
import { useState, type FormEvent } from 'react'
import EditDialog from './EditDialog'
import Help from './Help'

import { useSSHLoginStep } from './SSHLoginStep'
import SSHPassword, { type PasswordEntry } from './SSHPassword'
import StepForm from './StepForm'
import SSHFields, { CommandFields, GuideChoice, guideFor, PrepareSSH, type Guide } from './SSHFields'
import { input, without, type SettingsEditor } from './operations'
import { displayName, type useTelemetry } from './telemetry'

import { condition, DeviceList, nutClientLabel, ThresholdFields, thresholdFor, thresholdFrom } from './DeviceShutdown'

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
  const [loginChanged, setLoginChanged] = useState(false)
  const [showPasswords, setShowPasswords] = useState(false)
  const [entry, setEntry] = useState<PasswordEntry>('empty')
  const [savedRevision, setSavedRevision] = useState('')
  const keep = loginChanged ? '' : savedRevision
  const login = useSSHLoginStep(selected ?? '', revision)
  const verify = creating || entry !== 'empty'
  const passwordReady = verify ? entry === 'match' : !!keep
  const moving = enabled && configuringSSH && loginChanged
  const confirm = moving || (enabled && record?.ssh && command.trim() && (record.ssh.shutdown !== command.trim() || record.address !== address.trim()))

  function chooseGuide(choice: Guide) {
    setPreset(choice)
    setNetworkPreset(choice.label === 'Ubiquiti UniFi OS console')
    if (!customized || !command) {
      setCommand(choice.label === 'macOS' ? choice.command.replace('sudo -n ', 'sudo -S ') : choice.command)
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
    setLoginChanged(false)
    setPreset(guideFor(saved?.ssh))
    setCustomized(!!saved?.ssh?.shutdown)
    setCommand(saved?.ssh?.shutdown ?? '')
    setNetworkChoice(saved?.router)
    setNetworkPreset(false)
    setAddress(saved?.address ?? '')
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
      ip: input(fields, 'ssh-ip'), port: Number(input(fields, 'ssh-port')), user: input(fields, 'ssh-user'),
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
    const changed = await save({
      ...settings,
      devices: { ...devices, [name]: { adapter, ups: powerSource, address: input(fields, 'address'), ssh, threshold, router: ssh ? router : undefined } },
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
        <br />Select Test connection to check whether this account can shut down the device.
      </p>}
      <DeviceList key={credentialRevision} telemetry={telemetry} settings={settings} names={names} revision={revision}
        edit={edit} busy={busy} share={setSharing} />
      <p className="device-return">For automatic restarts, look for “Turn on when power returns” or “Restore on AC Power Loss” in the device’s power settings.</p>
    </section>
    {sharing && <Secondary ups={sharing} close={() => setSharing(undefined)} />}
    {selected !== null && <EditDialog title={record ? 'Edit device' : 'Add device'} close={() => { login.reset(); setSelected(null) }} busy={busy || removing}>
      <StepForm onBack={() => setShowPasswords(false)} onAdvance={form => {
        setShowPasswords(false)
        if (!creating) return
        const fields = new FormData(form)
        setReview({
          name: input(fields, 'name'),
          login: input(fields, 'ssh-user') + '@' + input(fields, 'ssh-ip') + ' · Port ' + input(fields, 'ssh-port'),
          timing: condition(thresholdFrom(fields)),
        })
      }} busy={busy || removing || login.pending} onSubmit={submit} error={formError || error} steps={[
        { title: 'Device details', fields: <>
        <label htmlFor="mapping-name">Device name</label>
        <TextField.Root required maxLength={64} name="name" id="mapping-name" placeholder="Office NAS" defaultValue={record ? selected : ''} />
        {enabled && <small>Shutdown stays on when you rename this device or adjust the threshold.</small>}
        <label htmlFor="mapping-address">Host name or IP address</label>
        <TextField.Root required maxLength={253} name="address" id="mapping-address" placeholder="192.168.1.20" aria-describedby={!record ? 'mapping-ip-help' : undefined} value={address} onChange={e => setAddress(e.target.value)}
          spellCheck={false} autoCapitalize="none" autoComplete="off" />
        {!record && <small id="mapping-ip-help">Check the device’s network settings or your router’s list of connected devices.</small>}
        {record?.ssh && address.trim() !== record.address && <small>This changes the address shown in the list. Check the IP address PowerAcorn uses for SSH in the next step.</small>}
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
            setLoginChanged(false)
            setAdapter(value === 'ssh' ? 'ssh' : 'native-nut')
          }} aria-describedby="mapping-adapter-help">
          <Option value="ssh">SSH</Option>
          <Option value="native-nut">{nutClientLabel}</Option>
        </Choice>
        <small id="mapping-adapter-help">{configuringSSH ?
          'SSH lets PowerAcorn shut down this device. Use NUT if it monitors the UPS itself.' :
          'The device uses Network UPS Tools (NUT) to decide when to shut down. Saving here only records which UPS powers it.'}</small>
        {creating && <GuideChoice preset={preset} choose={chooseGuide} />}
        {!configuringSSH && <Help title="How do I connect this device to the UPS?">
          <p>Check the device’s power settings for a network UPS or NUT client option. If it’s already connected, check that it shows the correct UPS and shutdown time.</p>
          <p>To share <strong>{displayName(powerSource, names)}</strong> from this server, save the device and open <strong>NUT sharing</strong>. Follow the instructions to set up a separate login for the device. If it can’t use a network UPS, choose SSH instead.</p>
        </Help>}
        </> },
        ...configuringSSH ? [
          ...creating ? [{ title: 'Prepare the device', fields: <PrepareSSH preset={preset} /> }] : [],
          { title: 'SSH connection', blocked: !passwordReady, onNext: verify ? login.test : undefined, fields: <>
            {!creating && <Help title="Device setup instructions"><PrepareSSH preset={preset} /></Help>}
            <SSHFields settings={record?.ssh} address={address.trim()} onLoginChange={setLoginChanged} />
            <SSHPassword visible={showPasswords} onVisibilityChange={setShowPasswords}
              entry={entry} onEntry={setEntry} keep={keep} onSaved={setSavedRevision}
              name={selected} revision={revision} pinned={!!record?.ssh?.fingerprint}
              busy={busy || removing} removing={setRemoving} removed={() => { setEnabled(false); refreshCredentials(n => n + 1) }} />
          </> },
          ...verify ? [login.step] : [],
          { title: 'Shutdown command and timing', fields: <>
            {!creating && <GuideChoice preset={preset} choose={chooseGuide} />}
            <CommandFields command={command} preset={preset} setCommand={value => { setCommand(value); setCustomized(true) }} />
            <label className="check-label"><Check checked={router} onCheckedChange={setNetworkChoice} /> This device provides the network</label>
            <small>Select this for a router or switch that connects PowerAcorn to other devices. Give those devices time to shut down first.</small>
            <ThresholdFields value={thresholdFor(settings, selected)} later={!record?.threshold && !referenced && router} />
            {enabled && !command.trim() && <p className="caution">Clearing the command turns shutdown off.</p>}
            {confirm && <>
              <label htmlFor="edit-password">Administrator password</label>
              <TextField.Root type="password" name="edit-password" id="edit-password" required maxLength={256} autoComplete="current-password" />
              <small>Enter your PowerAcorn password to confirm the new address, account or command.</small>
            </>}
          </> },
          ...creating ? [{ title: 'Review and save', fields: <>
            <div className="live-plan">
              <strong>{review.name} · {displayName(powerSource, names)}</strong>
              <p>{review.login}</p>
              {command.trim() ? <><code>{command}</code><p>{review.timing}</p></> : <p>No shutdown command set.</p>}
            </div>
            <p>Saving encrypts the device password. Automatic shutdown stays off until you turn it on.</p>
            {command.trim() ? <p>After saving, use <strong>Test connection</strong> to check whether this account can shut down the device. <strong>Test shutdown…</strong> can turn it off immediately, so save your work first.</p> :
              <p>Add a shutdown command before you turn on automatic shutdown.</p>}
            {router && <p className="caution">Shutting down this device can cut off the network. Set it to shut down last.</p>}
          </> }] : [],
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
