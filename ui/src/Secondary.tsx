import { Button, TextField } from '@radix-ui/themes'
import { useEffect, useState, type FormEvent } from 'react'
import { jsonRequest, requestMessage } from './api'
import StepForm from './StepForm'
import EditDialog from './EditDialog'
import { Check } from './Fields'

const path = '/api/v1/ups-setup/secondary'
const failure = 'Could not confirm NUT sharing. Reopen setup to check the saved settings.'
type Review = { ready: boolean; message: string; issue?: string; share?: { address?: string; logins: number } }

export default function Secondary({ ups, close }: { ups: string; close: () => void }) {
  const [review, setReview] = useState<Review>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [done, setDone] = useState<{ message: string; client?: string }>()
  const remove = review?.issue === 'configured'

  useEffect(() => {
    const controller = new AbortController()
    void jsonRequest<Review>(path + '?id=' + encodeURIComponent(ups), failure, { signal: controller.signal })
      .then(setReview).catch(reason => { if (!controller.signal.aborted) setError(requestMessage(reason, failure)) })
    return () => controller.abort()
  }, [ups])

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const fields = new FormData(event.currentTarget)
    const address = remove ? review?.share?.address ?? '' : String(fields.get('address')).trim()
    const token = remove ? '' : Array.from(crypto.getRandomValues(new Uint8Array(24)), byte => byte.toString(16).padStart(2, '0')).join('')
    const body = new URLSearchParams({ identifier: ups, token, address, password: String(fields.get('password')),
      confirm: remove ? 'remove' : 'restricted-network' })
    setBusy(true)
    setError('')
    try {
      const result = await jsonRequest<Review>(path, failure, { method: 'POST', body })
      if (!result.ready) { setError(result.message || failure); return }
      setDone({ message: result.message, client: remove ? undefined : 'MONITOR ' + ups + '@' + address + ' 1 poweracorn_secondary ' + token + ' secondary' })
    } catch (reason) { setError(requestMessage(reason, failure)) }
    finally { setBusy(false) }
  }

  return <EditDialog title="NUT network sharing" close={close} busy={busy}>
    <p>UPS · <code>{ups}</code></p>
    {done ? <>
      <p role="status">{done.message}</p>
      {done.client ? <>
        <h3>Configure the client</h3>
        <p>Save this line securely before closing. It contains the secondary password and won’t be shown again.</p>
        <p className="ssh-account"><code translate="no">{done.client}</code></p>
        <p>Use these values in the NAS network UPS settings or the client’s upsmon.conf. Verify the NAS reports this UPS online after restart. Check its shutdown delay and startup settings separately.</p>
      </> : <p>Keep the firewall restriction in place. Removing the account affects every client using it.</p>}
    </> : <>
      {!review && !error && <p role="status">Checking NUT settings…</p>}
      {review && <p>{review.message}</p>}
      {review?.ready && review.share && <StepForm busy={busy} onSubmit={submit} steps={[
          { title: 'Server address', fields: <>
        {remove ? <>
          <p>{review.share.address ? 'Configured at ' + review.share.address + ':3493' : 'Setup incomplete. Remove the partial account before trying again.'}</p>
          <p>NUT logins including this host · {review.share.logins}. This count cannot identify a particular client.</p>
        </> : <>
          <p>Use a NAS or server that accepts a custom UPS name, username and password. Check your Synology DSM version first. If it requires fixed credentials, this setup won’t work. Synology compatibility is unverified.</p>
          <label htmlFor="share-address">This server’s fixed local IPv4 address</label>
          <TextField.Root id="share-address" name="address" required maxLength={15} placeholder="192.168.1.20" />
          <small>Sharing starts after the next NUT server restart. Plan a server reboot during maintenance, with utility power stable. Check the client afterwards.</small>
        </>}
          </> },
          { title: 'Confirm access', fields: <>
        {remove ? <p>Clients will lose access at the next NUT server restart. This does not disconnect existing sessions immediately.</p> :
          <p className="caution">UPS readings may be public on this network and the client password can travel unencrypted. Restrict TCP port 3493 to trusted clients on an isolated network or encrypted tunnel first.</p>}
        <label className="import-device"><Check required />{remove ? 'Remove sharing for all clients at the next NUT restart.' : 'I restricted access to trusted clients.'}</label>
        <label htmlFor="share-password">PowerAcorn administrator password</label>
        <TextField.Root id="share-password" type="password" name="password" autoComplete="current-password" required />
          </> },
        ]} actions={<Button type="submit" className={remove ? 'action destructive' : 'action'} disabled={busy}>{busy ? 'Saving…' : remove ? 'Remove sharing' : 'Save sharing settings'}</Button>} />}
      {error && <p role="alert" className="feedback-error">{error}</p>}
    </>}
  </EditDialog>
}
