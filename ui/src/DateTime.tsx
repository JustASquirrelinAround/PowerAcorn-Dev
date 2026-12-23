import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { Choice, Option } from './Fields'
import { localDay } from './localTime'

const key = 'poweracorn.dateTime'
const dates = ['default', 'DD/MM/YYYY', 'MM/DD/YYYY', 'YYYY-MM-DD', 'DD.MM.YYYY', 'DD-MM-YYYY'] as const
const clocks = ['default', '12', '24'] as const
type Preferences = { date: typeof dates[number]; clock: typeof clocks[number] }
const defaults: Preferences = { date: 'default', clock: 'default' }

function read(): Preferences | undefined {
  try {
    const saved = JSON.parse(localStorage.getItem(key) ?? 'null')
    if (!dates.includes(saved?.date) && !clocks.includes(saved?.clock)) return undefined
    return {
      date: dates.includes(saved?.date) ? saved.date : defaults.date,
      clock: clocks.includes(saved?.clock) ? saved.clock : defaults.clock,
    }
  } catch {
    return undefined
  }
}

type Kind = 'full' | 'clock' | 'date' | 'calendar'

function formatter({ date, clock }: Preferences) {
  const hourCycle = clock === 'default' ? undefined : clock === '12' ? 'h12' : 'h23'
  const full = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'medium', hourCycle })
  const time = new Intl.DateTimeFormat(undefined, { timeStyle: 'medium', hourCycle })
  const day = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' })
  // A service record is a calendar day, even west of UTC.
  const calendar = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeZone: 'UTC' })

  return (value: string | number | Date, kind: Kind = 'full') => {
    const instant = new Date(value)
    if (Number.isNaN(instant.getTime())) return 'Unknown'
    if (kind === 'clock') return time.format(instant)
    if (date === 'default') {
      if (kind === 'calendar') return calendar.format(instant)
      return kind === 'date' ? day.format(instant) : full.format(instant)
    }
    const [year, month, dayOfMonth] = (kind === 'calendar' ? String(value) : localDay(instant)).split('-')
    const label = date.replace('YYYY', year).replace('MM', month).replace('DD', dayOfMonth)
    return kind === 'full' ? label + ' ' + time.format(instant) : label
  }
}

const Display = createContext<{
  preferences: Preferences
  format: ReturnType<typeof formatter>
  configured: boolean
  temporary: boolean
  update: (next: Preferences) => void
} | null>(null)

export function DateTimeProvider({ children }: { children: ReactNode }) {
  const [stored, setPreferences] = useState(read)
  const preferences = stored ?? defaults
  const [temporary, setTemporary] = useState(false)
  const format = useMemo(() => formatter(preferences), [preferences])

  useEffect(() => {
    function sync(event: StorageEvent) {
      if (event.key === key || event.key === null) {
        setPreferences(read())
        setTemporary(false)
      }
    }
    window.addEventListener('storage', sync)
    return () => window.removeEventListener('storage', sync)
  }, [])

  function update(next: Preferences) {
    setPreferences(next)
    try {
      localStorage.setItem(key, JSON.stringify(next))
      setTemporary(false)
    } catch {
      setTemporary(true)
    }
  }

  return <Display.Provider value={{ preferences, format, temporary, configured: !!stored && !temporary, update }}>{children}</Display.Provider>
}

export function useDateTime() {
  return useContext(Display)!
}

export function Timestamp({ value, kind }: { value: string; kind?: Kind }) {
  const { format } = useDateTime()
  return <time dateTime={value}>{format(value, kind)}</time>
}

const example = new Date(2026, 10, 23, 17, 8, 9)

export function DateTimeSettings({ setup = false }: { setup?: boolean }) {
  const { preferences, temporary, update, format } = useDateTime()
  const Heading = setup ? 'h3' : 'h2'
  return <section className={setup ? 'date-preferences' : 'date-preferences test-settings'} aria-labelledby="date-settings">
    <Heading id="date-settings">Date and time</Heading>
    <p aria-live="polite">{temporary ? 'This browser blocked saving. Changes last until you reload.' :
      'Changes save automatically in this browser. Times use your local time zone.'}</p>
    <div className="date-options">
      <div>
        <label htmlFor="date-format">Date format</label>
        <Choice id="date-format" value={preferences.date} onValueChange={value => {
          const date = dates.find(item => item === value)
          if (date) update({ ...preferences, date })
        }}>
          {dates.map(date => <Option key={date} value={date}>{date === 'default' ? 'Browser default' : date}</Option>)}
        </Choice>
      </div>
      <div>
        <label htmlFor="clock-format">Time format</label>
        <Choice id="clock-format" value={preferences.clock} onValueChange={value => {
          const clock = clocks.find(item => item === value)
          if (clock) update({ ...preferences, clock })
        }}>
          {clocks.map(clock => <Option key={clock} value={clock}>{clock === 'default' ? 'Browser default' : clock + '-hour'}</Option>)}
        </Choice>
      </div>
      <div className="date-example">Example <strong aria-live="polite">{format(example)}</strong></div>
    </div>
  </section>
}
