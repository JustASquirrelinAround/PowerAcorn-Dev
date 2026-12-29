import { toast } from 'sonner'
import { useEffect, useState } from 'react'
import { jsonBody, jsonRequest, requestMessage } from './api'
import type { UPSNames } from './telemetry'

export type BatteryRecord = { installed: string; review: string }
export type SSHSettings = { guide?: string; ip: string; port: number; user: string; fingerprint: string; shutdown: string }
export type Trigger = 'runtime' | 'charge' | 'time-on-battery' | 'low-battery'
export type Threshold = { trigger: Trigger; limit: number; secondaryTrigger?: Trigger; secondaryLimit?: number }
export function conditions(t: Threshold): Threshold[] {
  const first = { trigger: t.trigger, limit: t.limit }
  return t.secondaryTrigger ? [first, { trigger: t.secondaryTrigger, limit: t.secondaryLimit ?? 0 }] : [first]
}
export const shutdownEndpoint = '/api/v1/protected-devices/shutdown'
export type ShutdownStates = Record<string, { enabled: boolean; availability?: import('./Availability').Availability; result?: string; resultId?: string; ups: string; threshold: Threshold }>
export type ProtectedDevice = { router?: boolean; threshold?: Threshold; address: string; ups: string; adapter: 'native-nut' | 'ssh'; ssh?: SSHSettings }
export type ShutdownDraft = { secondSupply?: string; target: string; additional?: string[]; work?: number; reserve?: number; urgent?: boolean } & (
  { trigger?: 'runtime'; runtime: number } | { trigger: 'charge'; charge: number } | { trigger: 'low-battery' } | { trigger: 'time-on-battery'; elapsed: number }
)
export type RecoveryDraft = { secondSupply?: string; additional?: string[]; target: string; charge: number; stability: number }
export type Operations = {
  batteries: Record<string, BatteryRecord>
  devices: Record<string, ProtectedDevice>
  shutdown: Record<string, ShutdownDraft>
  recovery: Record<string, RecoveryDraft>
  notifications: string[]
}

export type Backup = { version: number; settings: Operations; names?: UPSNames; inventory?: import('./NUTImport').InventoryDevice[] }

export function backupSources(backup: Backup) {
  const s = backup.settings
  return [...new Set([...Object.keys(s.batteries), ...Object.keys(s.shutdown), ...Object.keys(s.recovery),
    ...Object.values(s.devices).map(d => d.ups), ...Object.keys(backup.names ?? {}), ...(backup.inventory ?? []).map(d => d.id),
    ...[...Object.values(s.shutdown), ...Object.values(s.recovery)].flatMap(d => d.secondSupply ? [d.secondSupply] : [])])]
}

export function migrate(backup: Backup, changes: Map<string, string>): Backup {
  const id = (key: string) => changes.get(key) ?? key
  const remap = <T>(records: Record<string, T>) => Object.fromEntries(Object.entries(records).map(([k, v]) => [id(k), v]))
  const supplies = <T extends { secondSupply?: string }>(plans: Record<string, T>) =>
    remap(Object.fromEntries(Object.entries(plans).map(([k, p]) => [k, p.secondSupply ? { ...p, secondSupply: id(p.secondSupply) } : p])))
  const s = backup.settings
  return {
    version: backup.version,
    names: backup.names && remap(backup.names),
    inventory: backup.inventory?.map(d => ({ ...d, id: id(d.id) })),
    settings: {
      batteries: remap(s.batteries), notifications: s.notifications,
      shutdown: supplies(s.shutdown), recovery: supplies(s.recovery),
      devices: Object.fromEntries(Object.entries(s.devices).map(([name, d]) => [name, { ...d, ups: id(d.ups) }])),
    },
  }
}
type DeviceEdit = { from: string; to?: string; remove?: boolean; password?: string; sshPassword?: string; loginCheck?: string; expected?: string }
export type SettingsEditor = {
  settings: Operations
  save: (settings: Operations, success: string, edit?: DeviceEdit) => Promise<boolean>
  clearFeedback: () => void
  busy: boolean
  names: UPSNames
  error: string
}
type Revision = { shutdownOff?: string[]; revision: string; settings: Operations }
export const settingsEndpoint = '/api/v1/operations-settings'

export function input(form: FormData, name: string): string {
  return String(form.get(name) ?? '').trim()
}

export function without<T>(map: Record<string, T>, id: string): Record<string, T> {
  const next = { ...map }
  delete next[id]
  return next
}

const loadFailure = 'Could not load saved settings. Select Reload settings to try again.'
const saveFailure = 'Could not confirm the change. Reload settings to check what was saved before retrying.'

export function useOperations() {
  const [current, setCurrent] = useState<Revision>()
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')
  const [revision, setRevision] = useState(0)

  useEffect(() => {
    const request = new AbortController()
    void jsonRequest<Revision>(settingsEndpoint, loadFailure, { signal: request.signal })
      .then(value => { if (!request.signal.aborted) { setCurrent(value); setError('') } })
      .catch(failure => { if (!request.signal.aborted) setError(requestMessage(failure, loadFailure)) })
      .finally(() => { if (!request.signal.aborted) setLoading(false) })
    return () => request.abort()
  }, [revision])

  function clearFeedback() {
    setMessage('')
    setError('')
  }

  function reload() {
    setMessage('')
    setLoading(true)
    setRevision(value => value + 1)
  }

  async function submit(path: string, payload: object, success: string) {
    if (!current || saving || loading) return false
    setSaving(true)
    clearFeedback()
    try {
      const updated = await jsonRequest<Revision>(path, saveFailure, jsonBody({ ...payload, revision: current.revision }))
      if (!updated?.revision || !updated.settings) throw new Error(saveFailure)
      setCurrent(updated)
      const warning = updated.shutdownOff?.length ? 'Shutdown turned off for ' + updated.shutdownOff.join(', ') + '.' : ''
      if (warning) toast.warning(warning)
      setMessage(warning ? success + ' ' + warning : success)
      return true
    } catch (failure) {
      setError(requestMessage(failure, saveFailure))
      return false
    } finally {
      setSaving(false)
    }
  }

  return { current, loading, saving, error, message, reload, clearFeedback,
    save: (settings: Operations, success: string, edit?: DeviceEdit) => submit(settingsEndpoint, { settings, edit }, success),
    restore: (backup: Backup, password: string) => submit(settingsEndpoint + '/restore', { backup, password }, 'Operations settings restored.'),
  }
}
