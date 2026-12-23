import { Spinner } from '@radix-ui/themes'
import Help from './Help'
import { CheckCircledIcon, CrossCircledIcon, ExclamationTriangleIcon } from '@radix-ui/react-icons'

// Only local messages belong here. The device cannot supply terminal text.
const outcomes = {
  authenticated: ['Password login verified', 'No shell opened. No commands ran.'],
  'public-key-only': ['This device only allows key login.', 'PowerAcorn needs password login for shutdown.'],
  'password-not-offered': ['Login method unavailable', 'No password sent. Check which sign-in methods the device allows for this account.'],
  'additional-auth-required': ['Another sign-in step required', 'The device accepted the password as one step. PowerAcorn can’t complete multi-step login.'],
  'unsupported-prompt': ['Unexpected sign-in prompt', 'PowerAcorn stopped at a prompt it couldn’t answer. It only answers one hidden password prompt.'],
  'password-interrupted': ['Login not confirmed', 'Check the username and saved password. If they work elsewhere, check the device’s SSH log for this connection.'],
  'authentication-unconfirmed': ['Login unconfirmed', 'The device didn’t complete a verifiable password exchange. Check its SSH login settings.'],
  'authentication-timeout': ['Login timed out', 'The device didn’t finish signing in within the time limit. Check its SSH log before retrying.'],
  'host-key-mismatch': ['The host key does not match', 'No password sent. Verify the fingerprint on the device before updating this mapping.'],
  'handshake-failed': ['SSH handshake failed', 'No password sent. Check that this port serves SSH and supports current host keys.'],
  unreachable: ['Could not connect', 'No password sent. Check the device address, SSH port and firewall.'],
}
const permissions = {
  allowed: 'The device reports that this account can run the saved command. No shutdown was requested.',
  executable: 'The program is installed, but this account is not root. Check shutdown permissions or use sudo.',
  'needs-password': 'Edit the device and select “Use the saved SSH password for sudo” if the passwords match.',
  'sudo-unverified': 'Could not confirm sudo permission. Check the command path and account permissions. If sudo asks for your login password, select “Use the saved SSH password for sudo” when editing the device.',
  unconfirmed: 'Could not confirm shutdown permission. Check the command and the account on the device.',
}
export type LoginReport = { permission?: keyof typeof permissions; interactive: boolean; result?: keyof typeof outcomes }

export function loginOutcome(value: string) {
  return Object.hasOwn(outcomes, value) ? value as keyof typeof outcomes : undefined
}

export default function SSHLoginReport({ report }: { report: LoginReport }) {
  const { result, interactive } = report
  if (!result) return <p role="status"><Spinner aria-hidden="true" /> Checking SSH login…</p>
  const success = result === 'authenticated'
  const checked = report.permission && Object.hasOwn(permissions, report.permission) ? report.permission : undefined
  const passed = success && (!checked || checked === 'allowed')
  const warning = success && !passed
  const Icon = passed ? CheckCircledIcon : warning ? ExclamationTriangleIcon : CrossCircledIcon
  const connected = result !== 'unreachable'
  const matched = connected && result !== 'handshake-failed' && result !== 'host-key-mismatch'
  const method = interactive ? 'Keyboard-interactive' : 'Password'
  const login = success ? method + ' · Signed in' :
    result === 'password-interrupted' ? 'Password supplied · Login unconfirmed' :
    result === 'additional-auth-required' ? 'First step accepted' : undefined
  const [title, detail] = outcomes[result]
  return <section className="ssh-report" aria-label="SSH login report">
    <div role={passed ? 'status' : 'alert'} className={warning ? 'caution' : undefined}>
      <strong className={passed ? 'ssh-saved' : warning ? undefined : 'ssh-failed'}><Icon aria-hidden="true" />{checked ?
        passed ? 'Login and shutdown permission verified' : checked === 'needs-password' ? 'Signed in. Sudo needs a password.' :
          'Signed in. Check shutdown permission.' : title}</strong>
      <p>{checked ? permissions[checked] : detail}</p>
    </div>
    {connected && <Help title="Details">
      <div className="ssh-trace">
        <span>Connected to device</span>
        {matched && <span>Host key matched</span>}
        {login && <span>{login}</span>}
        <span>Connection closed</span>
      </div>
    </Help>}
  </section>
}
