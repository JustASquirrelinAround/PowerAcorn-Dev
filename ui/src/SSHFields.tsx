import { Button, TextField } from '@radix-ui/themes'
import { Check, Choice, Option } from './Fields'
import { useState } from 'react'
import Help from './Help'
import type { SSHSettings } from './operations'

const templates = [
  { label: 'Custom command', command: '', help: 'Select a device guide to fill in a command, or enter your own.' },
  { label: 'Ubiquiti UniFi OS console', command: '/sbin/poweroff',
    help: 'For consoles such as a Dream Machine. Check console SSH access in UniFi OS and verify the poweroff path on your firmware. Switches and access points use different controls.' },
  { label: 'Synology NAS · DSM', command: 'sudo -n /usr/syno/sbin/synopoweroff',
    help: 'Check SSH under Control Panel → Terminal & SNMP. Verify that your DSM version provides synopoweroff and that your account may use sudo.' },
  { label: 'Generic Linux', command: 'sudo -n /usr/bin/systemctl poweroff', help: 'Choose an account with sudo permission on this machine.' },
  { label: 'Proxmox VE', command: 'sudo -n /usr/bin/systemctl poweroff',
    help: 'Verify guest shutdown order, cluster quorum and HA behavior before planning a node shutdown.' },
  { label: 'TrueNAS SCALE', command: 'sudo -n /usr/bin/systemctl poweroff',
    help: 'For Linux-based SCALE only. Check the supported shutdown method for your release and allow time for storage clients to disconnect.' },
  { label: 'QNAP NAS · QTS', command: '/sbin/poweroff',
    help: 'Check SSH access and the supported poweroff path on your exact QTS release. Confirm that the account can stop storage services cleanly.' },
  { label: 'macOS', command: 'sudo -n /sbin/shutdown -h now',
    help: 'Remote Login must be on. Leave the saved password option checked if sudo asks for your login password.' },
  { label: 'Windows · OpenSSH', command: 'shutdown.exe /s /t 0',
    help: 'Check OpenSSH Server and the Shut down the system user right. Use a Windows account with the required permission.' },
  { label: 'pfSense or OPNsense', command: '/sbin/shutdown -p now',
    help: 'Check that this firewall account opens a shell and supports this command on your release. Put the firewall last if other devices need it.' },
  { label: 'Linux · Debian or Ubuntu', command: 'sudo -n /usr/sbin/shutdown -h now',
    help: 'Verify the shutdown path on this host. Use Test connection after saving.' },
  { label: 'Linux · systemd', command: 'sudo -n /usr/bin/systemctl poweroff',
    help: 'Check the systemctl path and the account’s noninteractive sudo policy. A successful SSH login alone does not prove shutdown permission.' },
]

export default function SSHFields({ settings, address, onLoginChange }: {
  settings?: SSHSettings; address: string; onLoginChange: (changed: boolean) => void
}) {
  const [ip, setIP] = useState<string | undefined>(settings?.ip)
  const suggested = /^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/.test(address) && /^\d+(\.\d+){3}$/.test(address) || /^f[cd][a-f0-9]{2}:/i.test(address) ? address : ''

  function checkLogin(form: HTMLFormElement | null) {
    if (!settings || !form) return
    const fields = new FormData(form)
    onLoginChange(String(fields.get('ssh-ip')).trim() !== settings.ip ||
      Number(fields.get('ssh-port')) !== settings.port || String(fields.get('ssh-user')).trim() !== settings.user)
  }
  return <>
    <div className="ssh-fields">
      <label>SSH IP address
        <TextField.Root name="ssh-ip" required maxLength={39} value={ip ?? suggested} onChange={e => { setIP(e.target.value); checkLogin(e.target.form) }}
          placeholder="192.168.1.20" aria-describedby="ssh-ip-help" />
      </label>
      <label>SSH port
        <TextField.Root name="ssh-port" onChange={e => checkLogin(e.target.form)} required type="number" min="1" max="65535" defaultValue={settings?.port ?? 22} />
      </label>
    </div>
    <small id="ssh-ip-help">Use a private IPv4 or IPv6 address, such as 192.168.1.20 or fd12::20. Leave port 22 unless you changed it on the device.</small>
    <label htmlFor="ssh-user">SSH username</label>
    <TextField.Root id="ssh-user" name="ssh-user" onChange={e => checkLogin(e.target.form)} required maxLength={64} defaultValue={settings?.user}
      aria-describedby="ssh-user-help" autoComplete="off" autoCapitalize="none" spellCheck={false} />
    <small id="ssh-user-help">Enter the username you use to sign in to this device over SSH. Use a dedicated account if possible.</small>
    {settings?.fingerprint ? <Help title="Saved SSH fingerprint">
      <code className="ssh-account">{settings.fingerprint}</code>
      <input type="hidden" name="ssh-fingerprint" value={settings.fingerprint} />
    </Help> : <small>PowerAcorn will save the device fingerprint on first connection and warn you if it changes.</small>}
  </>
}

export type Guide = typeof templates[number]

export function guideFor(settings?: SSHSettings) {
  const matches = templates.filter(item => item.command === settings?.shutdown.replace(/^sudo -S /, 'sudo -n '))
  return matches.find(item => item.label === settings?.guide) ?? matches[0] ?? templates[0]
}

export function GuideChoice({ preset, choose }: { preset: Guide; choose: (value: Guide) => void }) {
  return <>
    <label htmlFor="ssh-template">Device guide</label>
    <Choice id="ssh-template" value={preset.label} onValueChange={value => {
      const choice = templates.find(item => item.label === value)
      if (choice) choose(choice)
    }}>
      {templates.map(item => <Option key={item.label} value={item.label}>{item.label}</Option>)}
    </Choice>
  </>
}

export function PrepareSSH({ preset }: { preset: Guide }) {
  const windows = preset.label === 'Windows · OpenSSH'
  const mac = preset.label === 'macOS'
  const steps = windows ? [
    'In Windows 10 or 11, search Settings for Optional features. Add OpenSSH Server if it isn’t installed. The OpenSSH Client alone won’t work.',
    'Open Services, find OpenSSH SSH Server and set Startup type to Automatic. Start the service.',
    'In Windows Defender Firewall, allow inbound OpenSSH Server on your private network. Keep it closed on public networks.',
    'Choose a local account with the “Shut down the system” right. Use its account password, not a Windows Hello PIN.',
    'Keep the PC awake during outages. For automatic startup, check Restore on AC Power Loss in BIOS or UEFI.',
  ] : mac ? [
    'Open System Settings → General → Sharing and turn on Remote Login.',
    'Under Remote Login, allow only the account you’ll use. Enter its short account name and login password in the next step.',
    'Use an account allowed to shut down with sudo. The preset uses the saved login password when sudo asks for it.',
    'A sleeping Mac may miss the request. Check the Energy settings for automatic startup after a power failure. FileVault may require someone to unlock the Mac.',
  ] : [
    preset.command ? preset.help : 'Enable SSH on this device and confirm its shutdown command in the manufacturer’s documentation.',
    'Allow SSH from the PowerAcorn server on your private network. Note the device’s IP address, SSH port and login.',
    'Check that the account can shut down this device. Enable startup when power returns if the model supports it.',
  ]
  return <div className="prepare-ssh">
    <strong>{windows ? 'Windows 10 and 11' : mac ? 'Mac Remote Login' : preset.command ? preset.label : 'Custom SSH device'}</strong>
    <ol>{steps.map(step => <li key={step}>{step}</li>)}</ol>
  </div>
}

export function CommandFields({ command, preset, setCommand }: {
  command: string; preset: Guide; setCommand: (command: string) => void
}) {
  const normalized = command.replace(/^sudo -S /, 'sudo -n ')
  const matches = templates.filter(item => item.command === normalized)
  return <>
    <small id="ssh-guide" aria-live="polite">{preset.help}</small>
    {matches.length > 1 && matches.includes(preset) && <input type="hidden" name="ssh-guide" value={preset.label} />}
    {preset.command && preset.command !== normalized &&
      <Button variant="ghost" className="text-action ssh-account" type="button" onClick={() => {
        setCommand(preset.command)
      }}>Use example <code translate="no">{preset.command}</code></Button>}
    <label htmlFor="ssh-shutdown">Shutdown command</label>
    <TextField.Root id="ssh-shutdown" name="ssh-shutdown" maxLength={256} value={command}
      onChange={event => { setCommand(event.target.value) }}
      placeholder="Enter a command or choose a device guide" aria-describedby="ssh-shutdown-help"
      autoComplete="off" autoCapitalize="none" spellCheck={false} />
    <small id="ssh-shutdown-help">Enter one command, without quotes, pipes or passwords.</small>
    {/^(?:\/usr\/bin\/)?sudo -[nS] /.test(command) && <>
      <label className="check-label"><Check checked={command.includes(' -S ')} onCheckedChange={usePassword => {
        setCommand(command.replace(/sudo -[nS] /, usePassword ? 'sudo -S ' : 'sudo -n '))
      }} /> Use the saved SSH password for sudo</label>
      <small>Choose this if sudo asks for the same password. PowerAcorn sends it through encrypted SSH only when prompted. The account still needs permission to run this command.</small>
    </>}
  </>
}
