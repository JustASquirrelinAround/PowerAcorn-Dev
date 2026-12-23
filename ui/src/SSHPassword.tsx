import { Button, TextField } from '@radix-ui/themes'
import { useEffect, useState } from 'react'
import { jsonBody, jsonRequest, requestMessage } from './api'
import Help from './Help'

const path = '/api/v1/protected-devices/ssh-key'
const failure = 'Could not check the saved password. Reopen Edit to try again.'
type Credential = { result: string; revision?: string; fingerprint?: string }

// Existing test keys cannot be used for shutdown. Keep removal available to
// upgrades so credentials never have to be abandoned to delete a device.
export default function SSHPassword({ name, revision, pinned, changed, busy, removing, removed }: {
  name: string; revision: string; pinned: boolean; changed: boolean; busy: boolean
  removing: (value: boolean) => void; removed: () => void
}) {
  const [saved, setSaved] = useState<string>()
  const [keys, setKeys] = useState<Record<string, string>>({})
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  useEffect(() => {
    if (!pinned) return
    const controller = new AbortController()
    for (const purpose of ['password', '', 'sudo-list']) {
      void jsonRequest<Credential>(path, failure, {
        ...jsonBody({ name, revision, purpose, action: 'status' }), signal: controller.signal,
      }).then(reply => {
        if (controller.signal.aborted) return
        if (purpose === 'password') {
          if (reply.result === 'key-missing') setSaved('')
          else if (reply.result === 'password-ready' && reply.revision) setSaved(reply.revision)
          else setError(failure)
        } else if (reply.result === 'key-ready' && reply.fingerprint) {
          const fingerprint = reply.fingerprint
          setKeys(current => ({ ...current, [purpose]: fingerprint }))
        }
      }).catch(() => { if (!controller.signal.aborted && purpose === 'password') setError(failure) })
    }
    return () => controller.abort()
  }, [name, revision, pinned])

  async function remove(purpose: string, expected: string) {
    removing(true)
    setError('')
    setNotice('')
    try {
      const fallback = 'Could not confirm removal. Reopen Edit to check the saved login.'
      const reply = await jsonRequest<Credential>(path, fallback, jsonBody({ name, revision, purpose, expected, action: 'remove' }))
      if (reply.result !== 'key-removed' && reply.result !== 'key-missing') throw new Error(fallback)
      if (purpose === 'password') {
        setSaved('')
        removed()
        setNotice('Password removed. Automatic shutdown is off.')
      } else {
        setKeys(current => Object.fromEntries(Object.entries(current).filter(([id]) => id !== purpose)))
        setNotice('SSH key removed from PowerAcorn.')
      }
    } catch (e) { setError(requestMessage(e, 'Could not remove the credential.')) }
    finally { removing(false) }
  }

  const keep = !changed && saved
  return <>
    <label htmlFor="edit-ssh-password">Device SSH password</label>
    <TextField.Root type="password" name="edit-ssh-password" id="edit-ssh-password" required={!keep}
      maxLength={256} autoComplete="new-password" aria-describedby="password-help" />
    <small id="password-help">{keep ? 'Leave blank to keep the saved password.' : changed ?
      'Enter the password for this login. PowerAcorn will check the saved fingerprint before signing in.' :
      'Use the password for this device. PowerAcorn stores it encrypted.'}</small>
    {keep && <input type="hidden" name="credential-revision" value={keep} />}
    {keep && <Help title="Remove saved password">
      <p>Removing this password turns off automatic shutdown for devices using this login.</p>
      <Button type="button" className="action destructive" disabled={busy} onClick={() => void remove('password', keep)}>Remove password</Button>
    </Help>}
    {Object.entries(keys).map(([purpose, fingerprint]) => <Help key={purpose} title={purpose ? 'Remove old SSH key for sudo' : 'Remove old SSH key'}>
      <p>Remove this SSH key from the device’s authorized keys first. Shutdown uses the device password.</p>
      <code className="ssh-account">{fingerprint}</code>
      <Button type="button" className="action destructive" disabled={busy} onClick={() => void remove(purpose, fingerprint)}>Remove SSH key</Button>
    </Help>)}
    {error && <p role="alert" className="feedback-error">{error}</p>}
    {notice && <p role="status">{notice}</p>}
  </>
}
