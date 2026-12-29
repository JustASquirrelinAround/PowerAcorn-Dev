import { Button } from '@radix-ui/themes'
import { useEffect, useRef, useState } from 'react'
import { jsonBody, jsonRequest, RequestFailure, requestMessage } from './api'
import { input } from './operations'
import SSHLoginReport, { loginOutcome, type LoginReport } from './SSHLoginReport'

type Reply = { result: string; keyboardInteractive?: boolean; fingerprint: string; loginCheck?: string }
type Review = { report?: LoginReport; error?: string; blocked?: boolean }
type Check = { label: string; report?: LoginReport; error?: string; fingerprint?: string; receipt?: string }
const fallback = 'Could not check the login. Check the device and try again.'

export function useSSHLoginStep(from: string, revision: string) {
  const [check, setCheck] = useState<Check>()
  const [permission, setPermission] = useState<Review>()
  const request = useRef<AbortController | null>(null)
  const pins = useRef(new Map<string, string>())
  useEffect(() => () => request.current?.abort(), [])

  function reset() {
    request.current?.abort()
    request.current = null
    pins.current.clear()
    setCheck(undefined)
    setPermission(undefined)
  }

  async function test(form: HTMLFormElement) {
    if (request.current) return
    const fields = new FormData(form)
    const ip = input(fields, 'address')
    const port = Number(input(fields, 'ssh-port'))
    const user = input(fields, 'ssh-user')
    const address = ip.includes(':') ? '[' + ip + ']' : ip
    const endpoint = address + ':' + port
    const label = user + '@' + endpoint
    const controller = new AbortController()
    request.current = controller
    setCheck({ label })
    try {
      const reply = await jsonRequest<Reply>('/api/v1/protected-devices/ssh-login', fallback, {
        ...jsonBody({ from, revision, ip, port, user, sshPassword: fields.get('edit-ssh-password'),
          fingerprint: pins.current.get(endpoint) }),
        signal: controller.signal,
      })
      if (controller.signal.aborted) return
      const result = loginOutcome(reply.result)
      if (!result || !reply.fingerprint || (result === 'authenticated' && !reply.loginCheck)) throw new Error(fallback)
      pins.current.set(endpoint, reply.fingerprint)
      setCheck({ label, fingerprint: reply.fingerprint,
        receipt: result === 'authenticated' ? reply.loginCheck : undefined,
        report: { result, interactive: !!reply.keyboardInteractive } })
    } catch (error) {
      if (!controller.signal.aborted) setCheck({ label, error: requestMessage(error, fallback) })
    } finally {
      if (request.current === controller) request.current = null
    }
  }

  async function review(form: HTMLFormElement) {
    const fields = new FormData(form)
    const command = input(fields, 'ssh-shutdown')
    if (!command || !check?.receipt || request.current) return
    const controller = new AbortController()
    request.current = controller
    setPermission({})
    const failure = 'Couldn’t check permission. You can save with shutdown off and use Test connection later.'
    const timer = window.setTimeout(() => controller.abort(), 15000)
    try {
      const reply = await jsonRequest<Pick<Reply, 'result' | 'keyboardInteractive'> & Pick<LoginReport, 'permission'>>(
        '/api/v1/protected-devices/ssh-login', failure, {
          ...jsonBody({ from, revision, command, loginCheck: check.receipt, fingerprint: check.fingerprint,
            ip: input(fields, 'address'), port: Number(input(fields, 'ssh-port')), user: input(fields, 'ssh-user'),
            sshPassword: fields.get('edit-ssh-password') }),
          signal: controller.signal,
        })
      if (controller.signal.aborted) return
      const result = loginOutcome(reply.result)
      if (!result) throw new Error(failure)
      setPermission({ report: { result, interactive: !!reply.keyboardInteractive,
        permission: result === 'authenticated' ? reply.permission ?? 'unconfirmed' : undefined },
        blocked: result === 'host-key-mismatch' })
    } catch (error) {
      if (request.current === controller) setPermission({ error: requestMessage(error, failure),
        blocked: error instanceof RequestFailure && [400, 401, 403, 409].includes(error.status ?? 0) })
    } finally {
      clearTimeout(timer)
      if (request.current === controller) request.current = null
    }
  }

  const checking = !!permission && !permission.report && !permission.error
  const pending = checking || (!!check && !check.error && !check.report)
  const reviewFields = checking ? <p role="status">Checking shutdown permission without shutting down the device…</p> :
    permission?.report ? <SSHLoginReport review report={permission.report} /> :
      permission?.error && <p role="alert" className="caution">{permission.error}</p>
  const fields = check && <>
    <strong className="ssh-account">{check.label}</strong>
    {check.error ? <p role="alert" className="feedback-error">{check.error}</p> :
      <SSHLoginReport report={check.report ?? { interactive: false }} />}
    {check.fingerprint && <small>SSH fingerprint<br /><code className="ssh-account">{check.fingerprint}</code><br />This identifies the device. If the fingerprint changes, PowerAcorn will block the login.</small>}
    {!pending && !check.receipt && <>
      <p>Select Back to correct the login details or Try again to use the same ones.</p>
      <Button type="button" className="action" onClick={e => { if (e.currentTarget.form) void test(e.currentTarget.form) }}>Try again</Button>
    </>}
  </>
  return { reset, test, check, pending, review, reviewFields, blocked: !!permission?.blocked, clearReview: () => setPermission(undefined),
    step: { title: 'Verify SSH login', fields, blocked: !check?.receipt } }
}
