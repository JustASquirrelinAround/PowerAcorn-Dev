import { useEffect, useState } from 'react'
import { jsonRequest } from './api'
import { conditions, shutdownEndpoint, type ShutdownStates, type Threshold } from './operations'

export type ShutdownMarker = Threshold & { name: string }

// Read the enabled plans from automation. An edited or imported mapping alone
// doesn't mean the device will be shut down.
export function useShutdownMarkers(active: boolean) {
  const [states, setStates] = useState<ShutdownStates | null>()
  useEffect(() => {
    if (!active) {
      setStates(undefined)
      return
    }
    let request: AbortController | undefined
    let timer: number
    async function refresh() {
      if (document.hidden || request) return
      request = new AbortController()
      const timeout = window.setTimeout(() => request?.abort(), 8000)
      const result = await jsonRequest<ShutdownStates>(shutdownEndpoint, 'Shutdown settings unavailable',
        { signal: request.signal }).catch(() => null)
      window.clearTimeout(timeout)
      if (!request) return
      request = undefined
      setStates(result)
      timer = window.setTimeout(refresh, 10000)
    }
    function onVisibility() {
      window.clearTimeout(timer)
      if (!document.hidden) void refresh()
    }
    void refresh()
    document.addEventListener('visibilitychange', onVisibility)
    return () => {
      document.removeEventListener('visibilitychange', onVisibility)
      window.clearTimeout(timer)
      request?.abort()
      request = undefined
    }
  }, [active])
  return active ? states : undefined
}

const order = ['runtime', 'charge', 'time-on-battery', 'low-battery']

export function markersFor(states: ShutdownStates, ups: string): ShutdownMarker[] {
  return Object.entries(states).flatMap(([name, state]) =>
    state.enabled && state.ups === ups && state.threshold ? [{ name, ...state.threshold }] : []
  ).sort((a, b) => order.indexOf(a.trigger) - order.indexOf(b.trigger) ||
    (a.trigger === 'time-on-battery' ? a.limit - b.limit : b.limit - a.limit) || a.name.localeCompare(b.name))
}

export function thresholdLabel(value: Threshold, sentence = false) {
  return conditions(value).map(c => oneLabel(c, sentence)).join(' or ')
}

function oneLabel({ trigger, limit }: Threshold, sentence: boolean) {
  switch (trigger) {
    case 'charge': return (sentence ? 'at ' : '') + limit + '% charge'
    case 'runtime': return (sentence ? 'at ' : '') + limit + ' min remaining'
    case 'time-on-battery': return 'after ' + limit + ' min on battery'
    case 'low-battery': return 'when the UPS reports low battery'
  }
}

export function ShutdownKey({ markers, chargeOnBar, runtimeOnBar }: {
  markers: ShutdownMarker[]; chargeOnBar: boolean; runtimeOnBar: boolean
}) {
  const other = markers.filter(({ trigger, secondaryTrigger }) => secondaryTrigger ||
    !(chargeOnBar && trigger === 'charge') && !(runtimeOnBar && trigger === 'runtime'))
  if (!other.length) return null
  return <section className="shutdown-key" aria-label="Automatic shutdown">
    <h3>Automatic shutdown <span>
      · {markers.length} {other.length < markers.length
        ? <><span className="device-unit">devices </span>total</>
        : markers.length === 1 ? 'device' : 'devices'}
    </span></h3>
    <ul>{other.map(marker => <li key={marker.name}>
      <bdi>{marker.name}</bdi> · Shuts down {thresholdLabel(marker, true)}
    </li>)}</ul>
  </section>
}
