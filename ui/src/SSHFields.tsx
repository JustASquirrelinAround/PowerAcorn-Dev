import { Button, TextField } from '@radix-ui/themes'
import { Check, Choice, Option } from './Fields'
import { useState } from 'react'
import Help from './Help'
import type { SSHSettings } from './operations'

const linuxAccount = 'Choose a Linux account that can shut down this computer with sudo. You’ll need its username and password.'
const linuxHelp = 'This command uses systemctl to turn off the computer. Check that your Linux version uses systemd and has systemctl in /usr/bin.'

const windows = 'shutdown.exe /s /t 0'
const windowsForce = 'shutdown.exe /s /f /t 0'

export function WindowsWarning({ command }: { command: string }) {
  if (command.trim().toLowerCase() !== windowsForce) return null
  return <p className="caution">Windows will force apps to close immediately. Unsaved work will be lost.</p>
}

function normalize(command: string) {
  if ([windows, windowsForce].includes(command.toLowerCase())) return windows
  return command.replace(/^sudo -S /, 'sudo -n ')
}

const linuxLabel = 'Linux (including Debian and Ubuntu)'
const templates = [
  {
    label: 'Custom command', command: '',
    steps: [
      'Open the device’s settings and look for SSH or Remote access. Turn on the SSH server and allow password sign-in.',
      'Choose an account that can shut down the device. Have its username and password ready.',
      'Find the shutdown command in the device manual. You’ll enter it after the login check. Running it yourself would turn off the device.',
    ],
    help: 'Use the shutdown command from the device manual. You can leave it blank to save the login and add the command later.',
  },
  {
    label: 'Ubiquiti UniFi OS console', command: '/sbin/poweroff',
    steps: [
      'Sign in to UniFi OS on the console, such as a Dream Machine. Open the console settings and turn on SSH.',
      'Set a password for console SSH. The SSH settings for switches and access points in the Network app are separate.',
      'Use root as the SSH username and the console SSH password. Your UniFi cloud login won’t work here.',
    ],
    help: 'Check that your version of UniFi OS supports /sbin/poweroff. If this console is your router, schedule it to shut down last.',
  },
  {
    label: 'Synology NAS · DSM', command: 'sudo -S /usr/syno/sbin/synopoweroff',
    steps: [
      'Sign in to DSM on the NAS. Open Control Panel → Terminal & SNMP → Terminal.',
      'Select Enable SSH service, check the port number and select Apply.',
      'Use the username and password of a DSM account in the administrators group.',
    ],
    help: 'Check that your version of DSM supports synopoweroff. By default, PowerAcorn uses your DSM password if sudo asks for it.',
  },
  {
    label: linuxLabel, command: 'sudo -n /usr/bin/systemctl poweroff',
    steps: [
      'On the Linux computer, look for Secure Shell (SSH) or Remote Login in Settings. If it’s missing, follow your distribution’s instructions to install and start OpenSSH Server.',
      linuxAccount,
    ],
    help: linuxHelp + ' If your system uses /usr/sbin/shutdown instead, choose the alternative below.',
  },
  {
    label: 'Proxmox VE', command: 'sudo -n /usr/bin/systemctl poweroff',
    steps: [
      'Open the Proxmox web interface. Select the server that runs your virtual machines and containers.',
      'Check that SSH is running. Use the server’s IP address and a Linux account. For example, the SSH username for root@pam is root.',
      'Check the shutdown order and time limits of your virtual machines and containers. Allow enough battery time for them to stop.',
    ],
    help: 'This turns off the whole Proxmox server. If it’s part of a cluster, check how losing this server affects quorum and high availability. A root login usually doesn’t need sudo.',
  },
  {
    label: 'TrueNAS SCALE', command: 'sudo -n /usr/bin/systemctl poweroff',
    steps: [
      'In TrueNAS SCALE, open System → Services. Some versions call this System Settings → Services.',
      'Edit SSH and allow password login for the group your account belongs to. Save, start SSH and select Start Automatically.',
      'Use a local account with SSH access and permission to shut down the NAS with sudo.',
    ],
    help: 'This command is for TrueNAS SCALE. Allow computers using the NAS to close their files before the NAS shuts down.',
  },
  {
    label: 'QNAP NAS · QTS', command: '/sbin/poweroff',
    steps: [
      'In QTS, open Control Panel → Network & File Services → Telnet / SSH.',
      'Select Allow SSH connection, check the port number and select Apply.',
      'Check which administrators can use SSH. Have the username and password for one of those accounts ready.',
    ],
    help: 'Check that your version of QTS supports /sbin/poweroff and that the account can stop the NAS safely.',
  },
  {
    label: 'macOS', command: 'sudo -S /sbin/shutdown -h now',
    steps: [
      'On the Mac, open System Settings → General → Sharing. Turn on Remote Login.',
      'Select the info button next to Remote Login. Under Allow access for, select Only these users and add the account PowerAcorn will use.',
      'Use the short name shown before @ in the SSH example and the Mac login password. Choose an account that can shut down the Mac with sudo.',
      'Keep the Mac awake so it can receive the request. If FileVault is on, someone may need to unlock the Mac after a restart.',
    ],
    help: 'By default, PowerAcorn uses your Mac login password if sudo asks for it. Check Energy settings if you want the Mac to start when power returns.',
  },
  {
    label: 'Windows · OpenSSH', command: windowsForce,
    steps: [
      'On the PC, search Settings for Optional features. Install OpenSSH Server if needed. OpenSSH Client alone can’t accept connections.',
      'Open the Start menu and search for Services. Select OpenSSH SSH Server, set Startup type to Automatic and start it.',
      'In Windows Defender Firewall, allow OpenSSH Server on private networks only.',
      'Use a local account that can shut down the PC. Enter its password instead of a Windows Hello PIN. Keep the PC awake.',
    ],
    help: 'Windows needs the “Shut down the system” permission. Check the PC’s BIOS or UEFI for “Restore on AC Power Loss” to restart automatically.',
  },
  {
    label: 'pfSense or OPNsense', command: '/sbin/shutdown -p now',
    steps: [
      'In pfSense, open System → Advanced → Admin Access. In OPNsense, open System → Settings → Administration.',
      'Find Secure Shell, enable SSH with password login and save. Keep SSH access limited to your local network.',
      'Choose an account that can run commands and shut down the firewall. A login that only shows a menu may not work.',
    ],
    help: 'Check that your firewall supports this command. If other devices depend on it for network access, set the firewall to shut down last.',
  },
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
    <small id="ssh-ip-help">Use a local address like 192.168.1.20 or fd12::20. The usual SSH port is 22.</small>
    <label htmlFor="ssh-user">SSH username</label>
    <TextField.Root id="ssh-user" name="ssh-user" onChange={e => checkLogin(e.target.form)} required maxLength={64} defaultValue={settings?.user}
      aria-describedby="ssh-user-help" autoComplete="off" autoCapitalize="none" spellCheck={false} />
    <small id="ssh-user-help">Use the account you chose on the device.</small>
    {settings?.fingerprint ? <Help title="Saved SSH fingerprint">
      <code className="ssh-account">{settings.fingerprint}</code>
      <input type="hidden" name="ssh-fingerprint" value={settings.fingerprint} />
    </Help> : <small>When you save, PowerAcorn remembers this device’s SSH fingerprint to recognize it next time.</small>}
  </>
}

export type Guide = typeof templates[number]

const linuxAlternative = 'sudo -n /usr/sbin/shutdown -h now'
const linuxGuide = templates.find(item => item.label === linuxLabel)!

export function guideFor(settings?: SSHSettings) {
  if (normalize(settings?.shutdown ?? '') === normalize(linuxAlternative)) return linuxGuide
  const matches = templates.filter(item => normalize(item.command) === normalize(settings?.shutdown ?? ''))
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
    <small>Choose a guide for a suggested command.</small>
  </>
}

export function PrepareSSH({ preset }: { preset: Guide }) {
  return <div className="prepare-ssh">
    <strong>{preset.command ? preset.label : 'Custom SSH device'}</strong>
    {preset.command && <small>This guide suggests a command. The login check won’t shut down your device. Use Test shutdown after saving to verify the command when it’s safe to turn the device off.</small>}
    <ol>{preset.steps.map(step => <li key={step}>{step}</li>)}</ol>
    <p>Have the device’s IP address and login ready. Use port 22 unless the device shows a different SSH port.</p>
    <small>Keep SSH on your home or office network. Don’t forward the SSH port on your router.</small>
  </div>
}

export function CommandFields({ command, preset, setCommand }: {
  command: string; preset: Guide; setCommand: (command: string) => void
}) {
  const normalized = normalize(command)
  const matches = templates.filter(item => normalize(item.command) === normalized)
  return <>
    <small id="ssh-guide" aria-live="polite">{preset.help}</small>
    {preset === linuxGuide && normalized !== normalize(linuxAlternative) &&
      <Button type="button" className="secondary-action" onClick={() => setCommand(linuxAlternative)}>Use /usr/sbin/shutdown instead</Button>}
    {matches.length > 1 && matches.includes(preset) && <input type="hidden" name="ssh-guide" value={preset.label} />}
    {preset.command && normalize(preset.command) !== normalized &&
      <Button variant="ghost" className="text-action ssh-account" type="button" onClick={() => {
        setCommand(preset.command)
      }}>Use suggested command <code translate="no">{preset.command}</code></Button>}
    <label htmlFor="ssh-shutdown">Shutdown command</label>
    <TextField.Root id="ssh-shutdown" name="ssh-shutdown" maxLength={256} value={command}
      onChange={event => { setCommand(event.target.value) }}
      placeholder="Enter a command or choose a device guide" aria-describedby="ssh-shutdown-help"
      autoComplete="off" autoCapitalize="none" spellCheck={false} />
    <small id="ssh-shutdown-help">Enter one command. Leave out passwords, quotation marks and pipes (|).</small>
    {normalized === windows && <>
      <label className="check-label"><Check checked={command.toLowerCase() === windowsForce}
        onCheckedChange={force => setCommand(force ? windowsForce : windows)} /> Force apps to close</label>
      <WindowsWarning command={command} />
      {command.toLowerCase() === windows && <small>Apps with unsaved work may prevent Windows from shutting down before the battery runs out.</small>}
    </>}
    {/^(?:\/usr\/bin\/)?sudo -[nS] /.test(command) && <>
      <label className="check-label"><Check checked={command.includes(' -S ')} onCheckedChange={usePassword => {
        setCommand(command.replace(/sudo -[nS] /, usePassword ? 'sudo -S ' : 'sudo -n '))
      }} /> Use the saved SSH password for sudo</label>
      <small>Sudo runs the command with administrator privileges. Select this if sudo asks for your SSH password. PowerAcorn sends it over the encrypted connection only when asked.</small>
    </>}
  </>
}
