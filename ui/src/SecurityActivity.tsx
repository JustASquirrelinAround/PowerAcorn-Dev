import RefreshButton from './RefreshButton'
import { Report } from './Help'
import { Button } from '@radix-ui/themes'
import { Timestamp } from './DateTime'
import { useState } from 'react'
import { jsonRequest, requestMessage } from './api'
import RecordTable from './RecordTable'

const actions = {
  'sample-retention': 'Change reading history',
  'power-recovery': 'Change automatic power recovery',
  'device-shutdown-test': 'Test device shutdown',
  'device-on': 'Turn on device shutdown', 'device-off': 'Turn off device shutdown',
  'approve-ssh': 'Approve SSH host', 'revoke-ssh': 'Revoke SSH approval', 'import-ssh-key': 'Import SSH key',
  'check-ssh-host': 'Verify SSH host',
  'create-ssh-key': 'Create SSH key', 'remove-ssh-key': 'Remove SSH key', 'authenticate-ssh-key': 'Test SSH key',
  'create-ssh-password': 'Save SSH password', 'remove-ssh-password': 'Remove SSH password', 'authenticate-ssh-password': 'Test SSH password',
  'create-ssh-sudo-list': 'Create sudo check key', 'remove-ssh-sudo-list': 'Remove sudo check key', 'authenticate-ssh-sudo-list': 'Check sudo policy',
  'usb-tune': 'Change USB driver settings', 'usb-add': 'Add USB UPS', 'usb-remove': 'Remove USB UPS',
  'native-secondary': 'Change NUT network sharing', 'ssh-enrollment-incomplete': 'SSH approval cleanup failed',
  'retire-native': 'Remove inactive shutdown rule', 'native-setup': 'Configure server protection', 'usb-setup': 'Apply USB setup', 'usb-reset': 'Restore pre-setup settings', 'usb-recover': 'Recover USB setup',
  'check-mail': 'Check SMTP connection', 'save-mail': 'Save SMTP server', 'disable-mail': 'Disable email',
  'password-reset': 'Reset administrator password',
  'sign-in': 'Sign in', 'sign-out': 'Sign out', 'revoke-session': 'Sign out another browser',
  'password-change': 'Change password', 'password-confirmation': 'Confirm password',
  'token-rotate': 'Issue API token', 'token-revoke': 'Revoke API token', 'monitor-access': 'Change monitor access',
  'http-monitor': 'Change HTTP listener', restore: 'Restore settings', 'forget-ups': 'Remove saved UPS', 'test-mail': 'Queue test email',
}
type Entry = { at: string; address: string; actor: string; action: keyof typeof actions; success: boolean }

export default function SecurityActivity() {
  const [entries, setEntries] = useState<Entry[]>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [limit, setLimit] = useState(10)
  async function load() {
    const fallback = 'Could not read security activity.'
    setBusy(true)
    setError('')
    try {
      setEntries(await jsonRequest<Entry[]>('/api/v1/access/activity', fallback))
      setLimit(10)
    } catch (cause) {
      setError(requestMessage(cause, fallback))
    } finally {
      setBusy(false)
    }
  }
  return <Report id="security-activity" title="Security activity" onOpenChange={open => { if (open && !busy) void load() }}>
    <p className="history-message">Up to 200 recent sign-ins, password checks and access changes. Addresses identify the direct connection to PowerAcorn.</p>
    {error && <p className="feedback-error" role="alert">{error}</p>}
    {entries && <RecordTable heading="security-activity" empty="No activity recorded yet."
      columns={['Action', 'Time', 'Account', 'Source address', 'Result']} rows={entries.slice(0, limit).map((entry, index) => ({
        id: entry.at + index,
        cells: [actions[entry.action], <Timestamp value={entry.at} />,
          entry.actor === 'root' ? 'Linux root' : entry.actor === 'administrator' ? 'Administrator' : 'Signed out',
          entry.actor === 'root' ? 'Host terminal' : <code>{entry.address || 'Unknown'}</code>,
          entry.success ? 'Succeeded' : <strong>Failed</strong>],
      }))} />}
    <div className="outage-actions">
      <RefreshButton disabled={busy} onClick={() => void load()}>{busy ? 'Loading…' : 'Refresh activity'}</RefreshButton>
      {entries && entries.length > limit && <Button variant="ghost" type="button" className="text-action" onClick={() => setLimit(limit + 10)}>Show older activity</Button>}
    </div>
  </Report>
}
