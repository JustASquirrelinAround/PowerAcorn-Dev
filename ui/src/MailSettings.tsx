import StepForm from './StepForm'
import Help from './Help'
import { Button, TextField } from '@radix-ui/themes'
import { Check, Choice, Option } from './Fields'
import { useState, type FormEvent } from 'react'
import EditDialog from './EditDialog'
import { eventNames } from './powerEvents'
import { displayName, type UPSNames } from './telemetry'
import { jsonBody, jsonRequest, requestMessage } from './api'
import type { Mail } from './MailDelivery'

const providers = [
  { name: 'Fastmail', host: 'smtp.fastmail.com', port: '465' },
  { name: 'Gmail', host: 'smtp.gmail.com', port: '587' },
  { name: 'Outlook.com', host: 'smtp-mail.outlook.com', port: '587' },
]
const initialEvents = ['on_battery', 'low_battery', 'utility_restored', 'communication_lost', 'battery_review', 'shutdown_failed', 'shutdown_uncertain', 'recovery_scheduled', 'recovery_failed']

export const mailPath = '/api/v1/notifications/mail'
export type Route = {
  endpoint: { host: string; port: number; tls: string; private: boolean; from: string; to: string; authenticate: boolean }
  devices: string[]
  events: string[]
  cooldown: number
  recoveryMinutes?: number
}

export default function MailSettings({ mail, names, ids, disable, close, saved }: {
  mail: Mail; names: UPSNames; ids: string[]; disable: boolean; close: () => void; saved: (value: Mail) => void
}) {
  const route = mail.route
  const server = route?.endpoint
  const [authenticate, setAuthenticate] = useState(server?.authenticate ?? true)
  const [host, setHost] = useState(server?.host ?? '')
  const [port, setPort] = useState(String(server?.port ?? 587))
  const [provider, setProvider] = useState('custom')
  const [privateRelay, setPrivateRelay] = useState(server?.private ?? false)
  const [mode, setMode] = useState(server?.tls ?? 'starttls')
  const [selected, setSelected] = useState(route?.events ?? initialEvents)
  const [devices, setDevices] = useState(route?.devices ?? [])
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const available = [...new Set([...ids, ...devices, ...route?.devices ?? []])]
  const title = disable ? 'Disable email delivery' : server ? 'Edit email alerts' : 'Set up email alerts'
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (saving) return
    const form = event.currentTarget
    const data = new FormData(form)
    const text = (name: string) => String(data.get(name) ?? '')
    const action = disable ? 'disable' : 'save'
    const change = disable ? {} : {
      route: {
        endpoint: { host: text('host').trim(), port: Number(text('port')), tls: mode, private: data.has('private'),
          from: text('from').trim(), to: text('to').trim(), authenticate },
        events: selected, devices, cooldown: Number(text('cooldown')),
        recoveryMinutes: selected.includes("devices_still_unreachable") ? Number(text("recoveryMinutes")) : undefined,
      },
      credentials: { username: text('username'), password: text('secret') },
    }
    const body = jsonBody({ action, revision: mail.revision, ...change })
    form.querySelectorAll<HTMLInputElement>('input[type=password]').forEach(field => { field.value = '' })
    setSaving(true)
    setError('')
    const fallback = 'Could not confirm the change. Close this window and select Refresh to check the saved settings.'
    try {
      saved(await jsonRequest<Mail>(mailPath, fallback, body))
    } catch (cause) {
      setError(requestMessage(cause, fallback))
      setSaving(false)
    }
  }
  return <EditDialog title={title} close={close} busy={saving}
    confirmation={disable && 'This removes the saved email server and credentials and cancels queued messages. Delivery history stays available.'}>
    <StepForm className="smtp-editor" onSubmit={submit} busy={saving} error={error}
      steps={disable ? [{ title: 'Disable email', fields: null }] : [
        { title: 'Email provider', fields: <>
        <label htmlFor="smtp-provider">Provider</label>
        <Choice id="smtp-provider" value={provider} onValueChange={name => {
          setProvider(name)
          const choice = providers.find(item => item.name === name)
          if (!choice) return
          setHost(choice.host)
          setPort(choice.port)
          setMode(choice.port === '465' ? 'implicit' : 'starttls')
          setAuthenticate(true)
          setPrivateRelay(false)
        }}>
          <Option value="custom">Custom SMTP server</Option>
          {providers.map(item => <Option value={item.name} key={item.name}>{item.name}</Option>)}
        </Choice>
        {provider === 'Outlook.com' && <p className="caution">These server settings only work if your provider accepts SMTP passwords. PowerAcorn cannot sign in with Microsoft OAuth.</p>}
        <label htmlFor="smtp-host">SMTP hostname or IPv4 address</label>
        <TextField.Root id="smtp-host" name="host" value={host} onChange={e => { setHost(e.target.value); setProvider('custom') }} required maxLength={253} placeholder="smtp.example.org" autoComplete="off" />
        <small>Use the settings from your email provider. Most accounts use port 587 with STARTTLS or port 465 with TLS.</small>
        <Help title="Advanced email settings">
          <p>PowerAcorn must trust the email server’s certificate. Sign-in supports PLAIN and LOGIN over TLS.</p>
          <div className="smtp-fields">
            <label>Port<Choice name="port" value={port} onValueChange={value => { setProvider('custom'); setPort(value); setMode(value === '465' ? 'implicit' : 'starttls') }}>
              {[587, 465, 2525, 25].map(port => <Option key={port} value={String(port)}>{port}</Option>)}
            </Choice></label>
            <label>Encryption<Choice name="tls" value={mode} onValueChange={value => { setMode(value); setProvider('custom') }}>
              <Option value="starttls">Require STARTTLS</Option><Option value="implicit">Implicit TLS</Option>
            </Choice></label>
          </div>
          <label className="import-device"><Check name="private" checked={privateRelay} onCheckedChange={setPrivateRelay} />
            <span>Use a private email server<small>Allow only private IPv4 addresses for this email server. The certificate must still match the host.</small></span>
          </label>
        </Help>
        <small>Port {port} · {mode === 'implicit' ? 'TLS' : 'STARTTLS'}{privateRelay && ' · Private network only'}</small>
        </> },
        { title: 'Power events', blocked: !selected.length, fields: <>
        <p>{selected.slice(0, 4).map(key => eventNames[key as keyof typeof eventNames]).join(' · ')}{selected.length > 4 && ' and ' + (selected.length - 4) + ' more'}</p>
        <Help title={'Email rules · ' + selected.length + ' events · ' + (devices.length ? devices.length + ' selected' : 'All UPS devices')}>
          <div>
            {available.length > 0 && <fieldset><legend>UPS devices</legend>
              <small>Leave all unchecked for every UPS. Server-wide connection events apply to all devices.</small>
              {available.map(id => <label className="import-device" key={id}><Check checked={devices.includes(id)}
                onCheckedChange={checked => setDevices(checked ? [...devices, id] : devices.filter(d => d !== id))} />
                <span>{displayName(id, names)}{names[id] && <small>{id}</small>}</span></label>)}
            </fieldset>}
            <fieldset><legend>Events to email</legend>
              <Button variant="ghost" type="button" className="text-action" onClick={() => setSelected(selected.length ? [] : Object.keys(eventNames))}>{selected.length ? 'Clear events' : 'Select all events'}</Button>
              {Object.entries(eventNames).map(([id, name]) => <label className="import-device" key={id}><Check checked={selected.includes(id)}
                onCheckedChange={checked => setSelected(checked ? [...selected, id] : selected.filter(k => k !== id))} />{name}</label>)}
            </fieldset>
            {selected.includes("devices_still_unreachable") && <label>Wait after power returns (minutes)
              <TextField.Root name="recoveryMinutes" type="number" min="1" max="120" required defaultValue={route?.recoveryMinutes || 5} />
              <small>Send one reminder per UPS if any protected device is still unreachable. Choose 1–120 minutes.</small>
            </label>}
            <label>Repeat alert cooldown (seconds)<TextField.Root name="cooldown" type="number" min="0" max="3600" required defaultValue={route?.cooldown ?? 0} /></label>
            <small>Cooldown limits repeats. A new outage after power returns can still send an alert.</small>

          </div>
        </Help>
        {!selected.length && <p role="alert">Select at least one event under Email rules.</p>}
        </> },
        { title: 'Addresses and sign-in', fields: <>
        <p className="ssh-account">Sending through <strong>{host}:{port}</strong></p>
        <div className="smtp-fields">
          <label>Sender email<TextField.Root name="from" type="email" required defaultValue={server?.from} maxLength={254} /></label>
          <label>Recipient email<TextField.Root name="to" type="email" required defaultValue={server?.to} maxLength={254} /></label>
        </div>
        <label className="import-device"><Check checked={authenticate} onCheckedChange={checked => setAuthenticate(checked)} />Sign in to the email server</label>
        {authenticate && <>
          <small>Fastmail and Gmail users should create an app password. Enter both credentials each time you save.</small>
          <div className="smtp-fields" key={[host, port, mode, privateRelay].join(':')}>
            <label>SMTP username<TextField.Root name="username" required autoComplete="off" maxLength={256} /></label>
            <label>SMTP password<TextField.Root name="secret" type="password" required autoComplete="new-password" maxLength={256} /></label>
          </div>
        </>}
        <small>Messages include NUT identifiers. Saving replaces the route and cancels queued messages.</small>
        </> },
      ]}
      actions={<Button type="submit" className={disable ? 'action destructive' : 'action'} disabled={saving || (!disable && !selected.length)}>
        {saving ? 'Saving…' : disable ? 'Remove email server and disable email' : 'Save email server'}</Button>}
    />
  </EditDialog>
}
