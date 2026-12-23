import { Badge, Button } from '@radix-ui/themes'
import Confirmation from './Confirmation'
import { Timestamp } from './DateTime'
import { useEffect, useState } from 'react'
import { jsonBody, jsonRequest, requestMessage } from './api'
import { displayName, type UPSNames } from './telemetry'
import { eventNames } from './powerEvents'
import RecordTable from './RecordTable'

import MailSettings, { mailPath as endpoint, type Route } from './MailSettings'
const labels = {
  'tls-error': 'TLS verification failed', 'auth-error': 'Sign-in rejected', blocked: 'Address blocked',
  queued: 'Queued', retry: 'Waiting to retry', failed: 'Failed', sending: 'Sending',
  uncertain: 'Unknown · check the email server', accepted: 'Accepted by email server', cancelled: 'Cancelled', expired: 'Expired',
}
type Delivery = { target?: string; id: number; at: string; device?: string; kind: keyof typeof eventNames | 'test'; attempts: number; status: keyof typeof labels }
export type Mail = { revision?: string; result?: string; route?: Route; state: 'configured' | 'disabled' | 'invalid'; deliveries?: Delivery[] }

export default function MailDelivery({ names, ids, refresh, busy, setBusy }: {
  names: UPSNames; ids: string[]; refresh: number; busy: boolean; setBusy: (value: boolean) => void
}) {
  const [editing, setEditing] = useState<{ mail: Mail; disable: boolean }>()
  const [mail, setMail] = useState<Mail>()
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')
  const [poll, setPoll] = useState(0)
  const pending = mail?.deliveries?.some(entry => ['queued', 'sending', 'retry'].includes(entry.status))
  useEffect(() => {
    const request = new AbortController()
    const fallback = 'Could not load email delivery history.'
    setBusy(true)
    setMessage('')
    setError('')
    void jsonRequest<Mail>(endpoint, fallback, { signal: request.signal })
      .then(result => { if (!request.signal.aborted) setMail(result) })
      .catch(cause => { if (!request.signal.aborted) setError(requestMessage(cause, fallback)) })
      .finally(() => { if (!request.signal.aborted) setBusy(false) })
    return () => request.abort()
  }, [refresh, poll, setBusy])

  useEffect(() => {
    if (pending && !busy && !error && !editing) {
      const timer = setTimeout(() => setPoll(value => value + 1), 10_000)
      return () => clearTimeout(timer)
    }
  }, [pending, busy, error, editing])

  async function check() {
    const fallback = 'Could not reach the SMTP server. Check its hostname, port and network connection.'
    setBusy(true)
    setMessage('')
    setError('')
    try {
      const result = await jsonRequest<Mail>(endpoint, fallback, jsonBody({ action: 'check', revision: mail?.revision }))
      setMail(result)
      if (result.result === 'connected') setMessage('Verified the encrypted connection' + (result.route?.endpoint.authenticate ? ' and SMTP login.' : '.') + ' No email was sent.')
      else setError(result.result === 'tls-error' ? 'Could not verify TLS. Check the certificate, hostname and encryption mode.' :
        result.result === 'auth-error' ? 'SMTP sign-in failed. Check the credentials and whether the email server accepts PLAIN or LOGIN over TLS.' :
        result.result === 'blocked' ? 'The email server address is outside the selected network. Review the private network option.' : fallback)
    } catch (cause) {
      setError(requestMessage(cause, fallback))
    } finally {
      setBusy(false)
    }
  }

  async function test() {
    const fallback = 'Could not confirm the test. Select Refresh and check the delivery status before trying again.'
    setBusy(true)
    setMessage('')
    setError('')
    try {
      setMail(await jsonRequest<Mail>(endpoint, fallback, jsonBody({ action: 'test' })))
      setMessage('Test email queued. Check delivery history for the result.')
    } catch (cause) {
      setError(requestMessage(cause, fallback))
    } finally {
      setBusy(false)
    }
  }

  return <section className="devices management mail-delivery" aria-labelledby="email-heading">
    <div className="records-heading">
      <h2 id="email-heading">Email alerts</h2>
      {mail?.revision && <Button className="action" type="button" disabled={busy} onClick={() => { setMessage(''); setEditing({ mail, disable: false }) }}>{mail.route ? 'Edit email alerts' : 'Set up email alerts'}</Button>}
    </div>
    {mail && <p className="table-description">{mail.route ? <>
      <strong>{mail.route.endpoint.host}:{mail.route.endpoint.port}</strong> · {mail.route.endpoint.tls === 'implicit' ? 'Implicit TLS' : 'STARTTLS'} · {mail.route.endpoint.authenticate ? 'Sign-in enabled' : 'No sign-in'}
      <br />{mail.route.endpoint.from} → {mail.route.endpoint.to}
    </> : mail.state === 'configured' ? 'The host manages delivery through its local SMTP server.' :
      mail.state === 'invalid' || !mail.revision ? 'Email is off. Check the host email server settings, mail service and encryption key.' :
      'Email is off. Choose an email server and the power events you want to receive.'}</p>}
    {mail?.state === 'configured' && <div className="mail-actions">
      {mail.route && <Button type="button" className="action" disabled={busy} onClick={() => void check()}>Check connection</Button>}
      <Button type="button" className="action" disabled={busy} onClick={() => void test()}>Send test email</Button>
      {mail.route && <Button variant="ghost" type="button" className="text-action" disabled={busy} onClick={() => { setMessage(''); setEditing({ mail, disable: true }) }}>Disable email</Button>}
    </div>}
    {editing && <MailSettings {...editing} ids={ids} names={names} close={() => setEditing(undefined)} saved={value => {
      setEditing(undefined)
      setMail(value)
      setError('')
      setMessage(value.route ? 'Email server saved. Check the connection, then send a test email.' : 'Email disabled. Pending messages were cancelled.')
    }} />}
    {error && <p role="alert" className="feedback-error">{error}</p>}
    {message && <Confirmation>{message}</Confirmation>}
    {mail && (mail.state === 'configured' || mail.deliveries?.length) ? <RecordTable heading="email-heading"
      columns={['Message', 'Event time', 'Attempts', 'Delivery status']} empty="No messages recorded yet."
      rows={(mail.deliveries ?? []).map(entry => ({
        id: String(entry.id),
        cells: [<>{entry.kind === 'test' ? 'Test email' : eventNames[entry.kind]}
          {entry.target && ` · ${entry.target}`}{entry.device && <small className="inventory-model">{displayName(entry.device, names)}</small>}</>,
          <Timestamp value={entry.at} />, entry.attempts, <Badge>
            {['uncertain', 'failed', 'auth-error', 'tls-error', 'blocked', 'expired'].includes(entry.status) ? <strong className="delivery-failure">{labels[entry.status]}</strong> : labels[entry.status]}</Badge>],
      }))} /> : null}
  </section>
}
