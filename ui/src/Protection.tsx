import { Button, TextField } from '@radix-ui/themes'
import { Check, Choice, Option } from './Fields'
import Secondary from './Secondary'
import { useState, type FormEvent } from 'react'
import EditDialog from './EditDialog'
import Help from './Help'

import { useSSHLoginStep } from './SSHLoginStep'
import SSHPassword from './SSHPassword'
import StepForm from './StepForm'
import SSHFields, { CommandFields, GuideChoice, guideFor, PrepareSSH, type Guide } from './SSHFields'
import { input, without, type SettingsEditor } from './operations'
import { displayName, type useTelemetry } from './telemetry'

import { condition, DeviceList, ThresholdFields, thresholdFor, thresholdFrom } from './DeviceShutdown'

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
  const [preset, setPreset] = useState(() => guideFor())
  const [customized, setCustomized] = useState(false)
  const [review, setReview] = useState({ name: '', login: '', timing: '' })
  const creating = configuringSSH && !record?.ssh
  const [command, setCommand] = useState('')
  const [loginChanged, setLoginChanged] = useState(false)
  const [showPasswords, setShowPasswords] = useState(false)
  const [enteredPassword, setEnteredPassword] = useState(false)
  const login = useSSHLoginStep(selected ?? '', revision)
  const verify = creating || enteredPassword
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
    setEnteredPassword(false)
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
        <br />Use Test connection to check shutdown permissions before turning on automatic shutdown.
      </p>}
      <DeviceList key={credentialRevision} telemetry={telemetry} settings={settings} names={names} revision={revision}
        edit={edit} busy={busy} share={setSharing} />
      <p className="device-return">To restart automatically, enable “Turn on when power returns” on each device.</p>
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
          onValueChange={value => { setEnteredPassword(false); setAdapter(value === 'ssh' ? 'ssh' : 'native-nut') }} aria-describedby="mapping-adapter-help">
          <Option value="native-nut">Its own NUT client</Option><Option value="ssh">SSH</Option>
        </Choice>
        <small id="mapping-adapter-help">Choose SSH to sign in to the device. If it already uses Native NUT to shut itself down, choose <strong>Its own NUT client</strong>.</small>
        {creating && <GuideChoice preset={preset} choose={chooseGuide} />}
        {adapter === 'native-nut' && <Help title="Connect a native NUT secondary">
          <p>Mapping a device records its power source. The remote device needs its own NUT monitor and a separate secondary account on a trusted NUT server.</p>
          <p>Verify the server, network protection and power outlet before using the UPS identifier <code>{powerSource}</code>. Keep the primary password on the primary host. After saving, open NUT sharing to configure this server. The client must accept a custom name and credentials.</p>
        </Help>}
        </> },
        ...configuringSSH ? [
          ...creating ? [{ title: 'Prepare the device', fields: <PrepareSSH preset={preset} /> }] : [],
          { title: 'SSH connection', onNext: verify ? login.test : undefined, fields: <>
            {!creating && <Help title="Device setup instructions"><PrepareSSH preset={preset} /></Help>}
            <SSHFields settings={record?.ssh} address={address.trim()} onLoginChange={setLoginChanged} />
            <SSHPassword visible={showPasswords} onVisibilityChange={setShowPasswords}
              entered={enteredPassword} onPassword={setEnteredPassword} name={selected} revision={revision} pinned={!!record?.ssh?.fingerprint} changed={loginChanged}
              busy={busy || removing} removing={setRemoving} removed={() => { setEnabled(false); refreshCredentials(n => n + 1) }} />
          </> },
          ...verify ? [login.step] : [],
          { title: 'Shutdown command and timing', fields: <>
            {!creating && <GuideChoice preset={preset} choose={chooseGuide} />}
            <CommandFields command={command} preset={preset} setCommand={value => { setCommand(value); setCustomized(true) }} />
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
          ...creating ? [{ title: 'Review and save', fields: <>
            <div className="live-plan">
              <strong>{review.name} · {displayName(powerSource, names)}</strong>
              <p>{review.login}</p>
              {command.trim() ? <><code>{command}</code><p>{review.timing}</p></> : <p>No shutdown command set.</p>}
            </div>
            <p>PowerAcorn encrypts the password when you save. Automatic shutdown starts off.</p>
            <p>After saving, use <strong>Test connection</strong> to check shutdown permissions. {command.trim() && <>To try a real power-off, save your work first and choose <strong>Test shutdown…</strong>.</>}</p>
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
