import { Button } from '@radix-ui/themes'
import { DesktopIcon, CheckIcon, ChevronRightIcon, CircleIcon, ExclamationTriangleIcon, EyeNoneIcon } from '@radix-ui/react-icons'
import { useEffect, useState } from 'react'
import { Toggle } from './Fields'
import { jsonRequest } from './api'
import { localDay } from './localTime'
import { mailPath } from './MailSettings'
import type { Mail } from './MailDelivery'
import { useOperations } from './operations'

const preference = 'poweracorn.hideChecklist'
// Only one of the monitor and Preferences is mounted at a time. Keep a page
// fallback so navigating between them works with browser storage blocked.
let fallback: boolean | undefined
export function useChecklistVisibility() {
  const [visible, setVisible] = useState(() => {
    if (fallback !== undefined) return fallback
    try { return localStorage.getItem(preference) !== '1' } catch { return true }
  })
  useEffect(() => {
    function sync(event: StorageEvent) {
      if (event.key === preference || event.key === null) {
        fallback = undefined
        setVisible(event.newValue !== '1')
      }
    }
    window.addEventListener('storage', sync)
    return () => window.removeEventListener('storage', sync)
  }, [])

  function change(show: boolean) {
    setVisible(show)
    try {
      if (show) localStorage.removeItem(preference)
      else localStorage.setItem(preference, '1')
      fallback = undefined
    } catch { fallback = show }
  }
  return { visible, change, temporary: fallback !== undefined }
}

export function ChecklistSetting() {
  const { visible, change, temporary } = useChecklistVisibility()
  return <section className="test-settings" aria-labelledby="checklist-title">
    <div className="test-row">
      <h2 id="checklist-title">Setup checklist</h2>
      <Toggle aria-label="Show setup checklist" aria-describedby="checklist-help" checked={visible} onCheckedChange={change} />
    </div>
    <p id="checklist-help">Show setup progress on the UPS monitor. Server protection status stays visible.</p>
    <p aria-live="polite">{temporary ? 'This change lasts until you reload. Your browser blocked saving.' :
      'Changes save automatically in this browser.'}</p>
  </section>
}

type Task = { label: string; section: string; status: string; complete: boolean }
export function SetupTasks({ navigate, shutdown, ups, name, supply, hide }: {
  navigate: (section: string) => void; shutdown: string; supply: string; ups: string; name: string; hide: () => void
}) {
  const { current, loading } = useOperations()
  const [mail, setMail] = useState<Mail['state'] | 'checking'>('checking')
  useEffect(() => {
    const request = new AbortController()
    void jsonRequest<Mail>(mailPath, 'Email status unavailable', { signal: request.signal })
      .then(result => { if (!request.signal.aborted) setMail(result.state) })
      .catch(() => { if (!request.signal.aborted) setMail('invalid') })
    return () => request.abort()
  }, [])

  const batteries = current?.settings?.batteries
  const dates = batteries?.[ups]
  const due = dates?.review && dates.review <= localDay()
  const recorded = Boolean(dates?.installed || dates?.review)
  const tasks: Task[] = [
    { label: 'UPS connection', section: 'UPS devices', status: 'Connected', complete: true },
    { label: supply ? 'Server protection · ' + supply : 'Server protection', section: 'This server', status: shutdown, complete: shutdown === 'On' },
    { label: 'Email alerts', section: 'Alerts', complete: mail === 'configured',
      status: mail === 'configured' ? 'Configured' : mail === 'disabled' ? 'Not set up' : mail === 'checking' ? 'Checking…' : 'Needs review' },
    { label: 'Battery service dates', section: 'UPS devices', complete: recorded && !due,
      status: loading ? 'Checking…' : !batteries ? 'Unavailable' : due ? 'Review due' : recorded ? 'Recorded' : 'Not recorded' },
  ]
  const count = tasks.filter(task => task.complete).length
  return <section className="setup-tasks" aria-label="Setup progress">
    <div className="setup-progress">
      <strong>{name}</strong>
      <span role="status">{loading || mail === 'checking' || shutdown === 'Checking…' ? 'Checking setup…' : count + ' of ' + tasks.length + ' complete'}</span>
    </div>
    <ul>
      {tasks.map(({ label, section, status, complete }) => {
        const review = status === 'Needs review' || status === 'Review due'
        const Icon = complete ? CheckIcon : review ? ExclamationTriangleIcon : CircleIcon
        return <li key={label}>
          <button type="button" className="setup-task" data-progress={complete ? 'done' : review ? 'review' : 'pending'}
            onClick={() => navigate(section)}>
            <Icon className="task-icon" aria-hidden="true" />
            <span>{label}</span>
            <span className="task-result">{status}</span>
            <ChevronRightIcon aria-hidden="true" />
          </button>
        </li>
      })}
      <li>
        <button type="button" className="setup-task" onClick={() => navigate('Other devices')}>
          <DesktopIcon className="task-icon" aria-hidden="true" />
          <span>Protect other devices</span>
          <span className="task-result">Optional</span>
          <ChevronRightIcon aria-hidden="true" />
        </button>
      </li>
    </ul>
    <div className="setup-footer">
      <Button type="button" variant="ghost" className="text-action" onClick={hide}><EyeNoneIcon aria-hidden="true" />Hide checklist</Button>
      <small>Show it again in Settings → Preferences.</small>
    </div>
  </section>
}
