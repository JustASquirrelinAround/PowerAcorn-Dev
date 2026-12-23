import { useEffect, useState } from 'react'

type Quality = 'waiting' | 'fresh' | 'stale' | 'offline'
type DeviceQuality = 'driver-disconnected' | 'stale' | 'not-listed' | 'unavailable'
type Source = 'nut' | 'simulation'
type Connection = 'connecting' | 'connected' | 'disconnected' | 'delayed' | 'invalid' | 'denied' | 'expired'

export type Device = {
  remote?: boolean
  id: string
  quality?: DeviceQuality
  state: string
  flags?: string
  charge?: number
  runtimeSeconds?: number
  runtimeReferenceSeconds?: number
  loadPercent?: number
  inputVolts?: number
  stableUtilitySeconds?: number
  onBatterySeconds?: number
  readings?: Record<string, number>
  details?: Record<string, string>
}

type Snapshot = { source: Source; quality: Quality; sampledAt?: string; devices: Device[] }
type JournalEntry = { time: string; message: string; device?: string }
type PowerObservation = { time: string; label: string }

export type UPSNames = Record<string, string>

export function displayName(id: string, names: UPSNames): string {
  return Object.hasOwn(names, id) ? names[id] || id : id
}

export const qualityLabel: Record<Quality, string> = {
  waiting: 'Waiting for the first reading',
  fresh: 'Readings current',
  stale: 'Readings out of date',
  offline: 'Communication lost',
}
export const connectionLabel: Record<Exclude<Connection, 'connected'>, string> = {
  connecting: 'Connecting',
  disconnected: 'Connection lost',
  delayed: 'Updates delayed',
  invalid: 'Readings unavailable',
  denied: 'Access denied',
  expired: 'Session expired',
}

export const priorityStatusLabels = {
  FSD: 'Forced shutdown', OFF: 'UPS output off', NOCOMM: 'UPS communication lost', WAIT: 'UPS waiting to start',
  OVER: 'UPS overloaded', ALARM: 'Active UPS alarm', RB: 'Replace battery', BYPASS: 'Bypass mode',
}

export function priorityStatus(flags: string[]) {
  return (['FSD', 'OFF', 'NOCOMM', 'WAIT', 'OVER', 'ALARM', 'RB', 'BYPASS'] as const).find(flag => flags.includes(flag))
}

export function powerLabel(device: Device): string {
  switch (device.quality) {
    case 'driver-disconnected': return device.remote ? 'Remote readings unavailable' : 'Driver disconnected'
    case 'stale': return 'Readings out of date'
    case 'not-listed': return 'No longer reported by NUT'
    case 'unavailable': return 'Readings unavailable'
  }
  const flags = device.flags?.split(/\s+/) ?? []
  const priority = priorityStatus(flags)
  if (priority) {
    const label = priorityStatusLabels[priority]
    const battery = device.state === 'on battery' && !['FSD', 'OFF', 'NOCOMM', 'WAIT'].includes(priority)
    return label + (battery ? ' · on battery' : '') + (flags.includes('LB') ? ' · low charge' : '')
  }
  if (device.state === 'on battery') return flags.includes('LB') ? 'On battery · low charge' : 'On battery'
  if (device.state === 'online') return flags.includes('CHRG') ? 'Online · charging' : 'Online'
  return 'Unknown'
}

export function snapshotLabel(snapshot?: Snapshot) {
  if (snapshot?.quality === 'fresh' && snapshot.devices.some(device => device.quality)) {
    return snapshot.devices.some(device => !device.quality) ? 'Some UPS readings unavailable' : 'UPS readings unavailable'
  }
  return qualityLabel[snapshot?.quality ?? 'waiting']
}

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function measurement(value: unknown, maximum = Infinity) {
  return typeof value === 'number' && Number.isFinite(value) && value >= 0 && value <= maximum ? value : undefined
}

function readMeasurements(source: unknown): Record<string, number> | undefined {
  if (!record(source)) return
  const readings: Record<string, number> = Object.create(null)
  for (const [key, value] of Object.entries(source)) {
    const minimum = key === 'battery.current' ? -Infinity : key.endsWith('.temperature') ? -273.15 : 0
    const maximum = key.startsWith('battery.charge.') ? 100 : Infinity
    if (typeof value === 'number' && Number.isFinite(value) && value >= minimum && value <= maximum) readings[key] = value
  }
  return readings
}

function readDetails(source: unknown): Record<string, string> | undefined {
  if (!record(source)) return
  const details: Record<string, string> = Object.create(null)
  for (const [key, value] of Object.entries(source)) {
    if (typeof value === 'string' && value.trim() && value.length <= 48 && !/[\p{C}]/u.test(value)) details[key] = value
  }
  return details
}

function parseSnapshot(data: string): Snapshot {
  const payload: unknown = JSON.parse(data)
  if (!record(payload) ||
      (payload.source !== 'nut' && payload.source !== 'simulation') ||
      (payload.quality !== 'waiting' && payload.quality !== 'fresh' && payload.quality !== 'stale' && payload.quality !== 'offline')) {
    throw new Error('Invalid UPS snapshot')
  }

  const sampledAt = typeof payload.sampledAt === 'string' && Number.isFinite(Date.parse(payload.sampledAt))
    ? payload.sampledAt : undefined
  if (payload.quality !== 'fresh') {
    return { source: payload.source, quality: payload.quality, sampledAt, devices: [] }
  }
  if (!sampledAt || !Array.isArray(payload.devices)) throw new Error('Incomplete UPS snapshot')

  const devices: Device[] = []
  const ids = new Set<string>()
  for (const device of payload.devices as unknown[]) {
    if (!record(device) || typeof device.id !== 'string' || !device.id || ids.has(device.id) ||
        typeof device.state !== 'string') {
      throw new Error('Invalid UPS device')
    }
    ids.add(device.id)
    if (device.quality !== undefined) {
      const quality = device.quality === 'driver-disconnected' || device.quality === 'stale' || device.quality === 'not-listed'
        ? device.quality : 'unavailable'
      devices.push({ id: device.id, remote: device.remote === true, state: 'unknown', quality })
      continue
    }
    devices.push({
      id: device.id,
      remote: device.remote === true,
      state: device.state,
      flags: typeof device.flags === 'string' && device.flags.length <= 96 &&
        device.flags.split(' ').every(flag => /^[A-Z][A-Z0-9_-]{0,15}$/.test(flag)) ? device.flags : undefined,
      charge: measurement(device.charge, 100),
      runtimeSeconds: measurement(device.runtimeSeconds),
      runtimeReferenceSeconds: measurement(device.runtimeReferenceSeconds, 2 ** 31 - 1) || undefined,
      loadPercent: measurement(device.loadPercent),
      inputVolts: measurement(device.inputVolts),
      stableUtilitySeconds: measurement(device.stableUtilitySeconds),
      onBatterySeconds: measurement(device.onBatterySeconds),
      readings: readMeasurements(device.readings),
      details: readDetails(device.details),
    })
  }
  return { source: payload.source, quality: payload.quality, devices, sampledAt }
}

type Telemetry = {
  snapshot?: Snapshot
  connection: Connection
  lastSample?: string
  hasSeenUPS: boolean
  lastDeviceIDs: string[]
  lastPower: Map<string, PowerObservation>
  journal: JournalEntry[]
}

export function waitingForUPS({ connection, snapshot, hasSeenUPS }: Telemetry): boolean {
  return connection === 'connected' && snapshot?.source === 'nut' && !hasSeenUPS &&
    (snapshot.quality === 'offline' || (snapshot.quality === 'fresh' && snapshot.devices.length === 0))
}

export function needsNUTHelp({ connection, snapshot }: Telemetry): boolean {
  return connection === 'connected' && snapshot?.source === 'nut' &&
    (snapshot.quality === 'offline' || snapshot.quality === 'stale' ||
      (snapshot.quality === 'fresh' && (!snapshot.devices.length || snapshot.devices.some(device => device.quality))))
}

export function useTelemetry(guest: boolean) {
  const [telemetry, setTelemetry] = useState<Telemetry>({
    connection: 'connecting', hasSeenUPS: false, lastDeviceIDs: [], lastPower: new Map(), journal: [],
  })

  useEffect(() => {
    const endpoint = guest ? '/api/v1/monitor' : '/api/v1'
    let stream: EventSource
    let probe: AbortController | undefined
    let timeout: ReturnType<typeof setTimeout>
    let reconnect: ReturnType<typeof setTimeout>

    function setConnection(connection: Connection) {
      if (connection === 'denied' || connection === 'expired') {
        setTelemetry({ connection, hasSeenUPS: false, lastDeviceIDs: [], lastPower: new Map(), journal: [] })
        return
      }
      setTelemetry(previous => previous.connection === connection ? previous : { ...previous, connection })
    }

    function scheduleTimeout() {
      clearTimeout(timeout)
      timeout = setTimeout(() => setConnection('delayed'), 10_000)
    }

    function cancelProbe() {
      probe?.abort()
      probe = undefined
    }

    function handleMessage({ data }: MessageEvent<string>) {
      cancelProbe()
      let snapshot: Snapshot
      try {
        snapshot = parseSnapshot(data)
      } catch {
        setConnection('invalid')
        scheduleTimeout()
        return
      }

      scheduleTimeout()
      const observedAt = new Date().toISOString()
      setTelemetry(previous => {
        const events: JournalEntry[] = []
        let lastPower = previous.lastPower
        if (snapshot.quality === 'fresh' && snapshot.sampledAt) {
          const time = snapshot.sampledAt
          if (snapshot.devices.length && previous.hasSeenUPS &&
              (previous.connection !== 'connected' || previous.snapshot?.quality !== 'fresh')) {
            events.push({ time, message: 'UPS communication restored' })
          }
          const previousStates = new Map(previous.snapshot?.devices.map(device => [device.id, powerLabel(device)]))
          lastPower = new Map()
          for (const device of snapshot.devices) {
            const state = powerLabel(device)
            const priority = priorityStatus(device.flags?.split(/\s+/) ?? [])
            const hasPowerState = !device.quality && (priority === 'FSD' || priority === 'OFF' ||
              device.state === 'online' || device.state === 'on battery')
            const observation = hasPowerState ? { time, label: state } : guest ? undefined : previous.lastPower.get(device.id)
            if (observation) lastPower.set(device.id, observation)
            if (state !== previousStates.get(device.id)) {
              events.push({ time, device: device.id, message: state })
            }
          }
        } else if (snapshot.quality === 'offline' && previous.snapshot?.quality !== 'offline' &&
                   (snapshot.source === 'simulation' || previous.hasSeenUPS)) {
          events.push({ time: observedAt, message: 'UPS communication lost' })
        }
        return {
          snapshot,
          connection: 'connected',
          lastSample: snapshot.quality === 'fresh' ? snapshot.sampledAt : previous.lastSample ?? snapshot.sampledAt,
          hasSeenUPS: previous.hasSeenUPS || snapshot.devices.length > 0,
          lastDeviceIDs: snapshot.quality === 'fresh' ? snapshot.devices.map(device => device.id) : previous.lastDeviceIDs,
          lastPower,
          journal: events.length ? [...events, ...previous.journal].slice(0, 5) : previous.journal,
        }
      })
    }
    async function handleError() {
      cancelProbe()
      const request = new AbortController()
      probe = request
      const limit = setTimeout(() => request.abort(), 4_000)
      clearTimeout(timeout)
      setConnection('disconnected')
      // An HTTP rejection can close EventSource permanently. Ordinary interruptions use its native retry.
      try {
        const response = await fetch(endpoint + '/snapshot', { signal: request.signal })
        void response.body?.cancel().catch(() => {})
        if (probe !== request) return
        if (response.status === 401 || response.status === 403) {
          setConnection(!guest && response.status === 401 ? 'expired' : 'denied')
          stream.close()
          return
        }
      } catch {
        // Retry a closed stream even when the server cannot answer the access check yet.
      } finally {
        clearTimeout(limit)
      }
      if (probe === request && stream.readyState === EventSource.CLOSED) {
        reconnect = setTimeout(connect, 3_000)
      }
    }

    function connect() {
      stream = new EventSource(endpoint + '/events')
      stream.onmessage = handleMessage
      stream.onerror = () => void handleError()
      scheduleTimeout()
    }

    connect()
    return () => {
      cancelProbe()
      clearTimeout(timeout)
      clearTimeout(reconnect)
      stream.close()
    }
  }, [guest])

  return telemetry
}
