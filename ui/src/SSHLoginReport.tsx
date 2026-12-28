import { Spinner } from '@radix-ui/themes'
import Help from './Help'
import { CheckCircledIcon, CrossCircledIcon, ExclamationTriangleIcon } from '@radix-ui/react-icons'

// Only local messages belong here. The device cannot supply terminal text.
const outcomes = {
  authenticated: ['Password login verified', 'PowerAcorn signed in and disconnected without running any commands.'],
  'public-key-only': ['This device only accepts SSH keys.', 'PowerAcorn needs password login for shutdown.'],
  'password-not-offered': ['Password login unavailable', 'No password sent. Check that the device allows this account to sign in with a password over SSH.'],
  'additional-auth-required': ['Another sign-in step required', 'The device accepted the password as one step. PowerAcorn can’t complete multi-step login.'],
  'unsupported-prompt': ['Unexpected sign-in prompt', 'PowerAcorn stopped at a prompt it couldn’t answer. It only answers one hidden password prompt.'],
  'password-interrupted': ['Login not confirmed', 'Check the device username and password. If they’re correct, make sure this account can sign in over SSH.'],
  'authentication-unconfirmed': ['Login unconfirmed', 'PowerAcorn couldn’t confirm that the device accepted your password. Check the account’s SSH settings.'],
  'authentication-timeout': ['Login timed out', 'Check that the device is awake and connected to your network, then try again.'],
  'host-key-mismatch': ['The device’s SSH fingerprint changed', 'No password sent. Check the IP address and confirm whether the device was replaced or reset before you set it up again.'],
  'handshake-failed': ['Couldn’t start an SSH connection', 'No password sent. Check that SSH is turned on and that the port matches the one in the device settings.'],
  unreachable: ['Could not connect', 'No password sent. Make sure the device is awake, check its IP address and SSH port, and check whether its firewall blocks SSH.'],
}
const permissions = {
  allowed: 'The device reports that this account can run this command. No shutdown was requested.',
  executable: 'The program is installed, but this account is not root. Check shutdown permissions or use sudo.',
  'needs-password': 'Select “Use the saved SSH password for sudo” if the passwords match.',
  'sudo-unverified': 'Could not confirm sudo permission. Check the command path and account permissions. If sudo asks for your login password, select “Use the saved SSH password for sudo”.',
  unconfirmed: 'Could not confirm shutdown permission. Check the command and the account on the device.',
}
export type LoginReport = { permission?: keyof typeof permissions; interactive: boolean; result?: keyof typeof outcomes }

export function loginOutcome(value: string) {
  return Object.hasOwn(outcomes, value) ? value as keyof typeof outcomes : undefined
}

export default function SSHLoginReport({ report, review = false }: { report: LoginReport; review?: boolean }) {
  const { result, interactive } = report
  if (!result) return <p role="status"><Spinner aria-hidden="true" /> Checking SSH login…</p>
  const success = result === 'authenticated'
  const checked = report.permission && Object.hasOwn(permissions, report.permission) ? report.permission :
    success && review ? 'unconfirmed' : undefined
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
  return <section className={review ? "ssh-report review" : "ssh-report"} aria-label="SSH login report">
    <div role={passed ? 'status' : 'alert'} className={warning ? 'caution' : undefined}>
      <strong className={passed ? 'ssh-saved' : warning ? undefined : 'ssh-failed'}><Icon aria-hidden="true" />{checked ?
        passed ? 'Login and shutdown permission verified' : checked === 'needs-password' ? 'Signed in. Sudo needs a password.' :
          'Signed in. Check shutdown permission.' : title}</strong>
      <p>{checked ? permissions[checked] : detail}</p>
    </div>
    {connected && !review && <Help title="Details">
      <div className="ssh-trace">
        <span>Connected to device</span>
        {matched && <span>Host key matched</span>}
        {login && <span>{login}</span>}
        <span>Connection closed</span>
      </div>
    </Help>}
  </section>
}
