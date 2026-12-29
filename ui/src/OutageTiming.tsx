import { Timestamp } from './DateTime'
import EditDialog from './EditDialog'
import RecordTable from './RecordTable'
import type { PowerEvent } from './powerEvents'

// Shutdown records are written independently of the UPS journal. Match the
// qualifying sample (older builds only have a result) within the same UPS run.
// A slow SSH reply can arrive after the UPS has returned to utility power.
export function outageTiming(events: PowerEvent[], start: PowerEvent) {
  const sameUPS = events.filter(e => e.device === start.device)
  const began = Date.parse(start.at)
  const boundaries = sameUPS.filter(e => e.id > start.id &&
    ['on_battery', 'utility_restored', 'device_removed', 'device_added'].includes(e.kind))
  const end = boundaries.sort((a, b) => a.id - b.id)[0]
  const until = end ? Date.parse(end.at) : Infinity
  const low = sameUPS.filter(e => e.kind === 'low_battery' && e.outage?.id === start.outage?.id &&
    Date.parse(e.at) >= began && Date.parse(e.at) < until).sort((a, b) => a.id - b.id)[0]
  const attempts = sameUPS.filter(e => {
    if (!e.target || !e.kind.startsWith('shutdown_') || e.detail?.startsWith('Manual test')) return false
    const at = Date.parse(e.timing?.observed ?? e.at)
    return at >= began && at < until
  }).sort((a, b) => Date.parse(a.at) - Date.parse(b.at))
  return { attempts, low }
}

function relative(at: string, low: PowerEvent) {
  const delta = Date.parse(low.at) - Date.parse(at)
  if (!Number.isFinite(delta)) return '—'
  if (!delta) return 'At low battery'
  const seconds = Math.abs(delta) / 1000
  const time = seconds < 0.1 ? '<0.1 s' : seconds < 60 ? seconds.toFixed(1) + ' s' :
    Math.floor(seconds / 60) + ' min ' + Math.floor(seconds % 60) + ' s'
  return time + (delta > 0 ? ' before' : ' after')
}

export default function OutageTiming({ timing, name, started, close }: {
  timing: ReturnType<typeof outageTiming>; name: string; started: string; close: () => void
}) {
  const { attempts, low } = timing
  const gap = low?.beforeGap || low?.outage?.interrupted
  const when = (at: string) => <><Timestamp value={at} kind="clock" />
    {low && !gap && <small>{relative(at, low)}</small>}</>
  return <EditDialog title="Shutdown timing" close={close}>
    <div className="outage-timing management">
      <p id="timing-ups"><strong>{name}</strong> · On battery <Timestamp value={started} /></p>
      <p>{low ? <>Low battery reported <Timestamp value={low.at} />.
        {gap && ' A gap in readings prevents a reliable comparison.'}</> :
        'No low-battery signal was recorded for this outage.'}</p>
      <RecordTable heading="timing-ups" columns={['Device', 'Command result', 'Dispatch attempt', 'Result recorded']}
        rows={attempts.map(e => ({ id: String(e.id), cells: [
          e.target, e.kind === 'shutdown_completed' ? 'Accepted' : e.kind === 'shutdown_failed' ? 'Failed' : 'Unconfirmed',
          e.timing?.dispatch ? when(e.timing.dispatch) : 'Not recorded', when(e.at),
        ] }))} />
      <p className="history-note">{low && !gap && 'Intervals are relative to the first low-battery signal. '}
        A successful command doesn’t tell us when the device powered off.</p>
    </div>
  </EditDialog>
}
