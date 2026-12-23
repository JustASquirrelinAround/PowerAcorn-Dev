import { createContext, useContext, useEffect, useState, type ReactNode } from 'react'
import { CheckIcon, DesktopIcon, MoonIcon, SunIcon } from '@radix-ui/react-icons'
import { Theme } from '@radix-ui/themes'
import { DropdownMenu, Tooltip } from 'radix-ui'
import { Toaster } from 'sonner'

const key = 'poweracorn.theme'
const options = {
  system: { label: 'System', Icon: DesktopIcon },
  light: { label: 'Light', Icon: SunIcon },
  dark: { label: 'Dark', Icon: MoonIcon },
}
type Choice = keyof typeof options
function choice(value?: string | null): Choice {
  return value === 'light' || value === 'dark' ? value : 'system'
}

const Preferences = createContext<{ theme: Choice; temporary: boolean; select: (value: string) => void } | null>(null)
const scheme = window.matchMedia('(prefers-color-scheme: dark)')

export function Appearance({ children }: { children: ReactNode }) {
  const [theme, setTheme] = useState(() => choice(document.documentElement.dataset.theme))
  const [temporary, setTemporary] = useState(false)
  const [dark, setDark] = useState(scheme.matches)
  const appearance = theme === 'system' ? (dark ? 'dark' : 'light') : theme

  function apply(next: Choice) {
    document.documentElement.dataset.theme = next
    setTheme(next)
  }

  useEffect(() => {
    const update = () => setDark(scheme.matches)
    function sync(event: StorageEvent) {
      if (event.storageArea === localStorage && (event.key === key || event.key === null)) {
        setTemporary(false)
        apply(choice(event.newValue))
      }
    }
    scheme.addEventListener('change', update)
    window.addEventListener('storage', sync)
    return () => {
      scheme.removeEventListener('change', update)
      window.removeEventListener('storage', sync)
    }
  }, [])

  function select(value: string) {
    const next = choice(value)
    apply(next)
    try {
      localStorage.setItem(key, next)
      setTemporary(false)
    } catch {
      setTemporary(true)
    }
  }

  return <Preferences.Provider value={{ theme, select, temporary }}>
    <Theme appearance={appearance} accentColor="jade" grayColor="sage" radius="medium" hasBackground={false}>
      {children}
      <Toaster theme={appearance} position="bottom-right" duration={6000} closeButton
        containerAriaLabel="Save confirmations" toastOptions={{ closeButtonAriaLabel: 'Dismiss confirmation' }} />
    </Theme>
  </Preferences.Provider>
}

export function ThemeMenu() {
  const { theme, select } = useContext(Preferences)!
  const { Icon, label } = options[theme]
  return <DropdownMenu.Root modal={false}>
    <Tooltip.Root>
      <Tooltip.Trigger asChild>
        <DropdownMenu.Trigger className="theme-trigger" aria-label={'Theme: ' + label}>
          <Icon aria-hidden="true" /><span>Theme</span>
        </DropdownMenu.Trigger>
      </Tooltip.Trigger>
      <Tooltip.Portal>
        <Tooltip.Content className="theme-tip" sideOffset={6} collisionPadding={10}>Theme: {label}</Tooltip.Content>
      </Tooltip.Portal>
    </Tooltip.Root>
    <DropdownMenu.Content className="theme-menu" align="end" sideOffset={8} collisionPadding={12} aria-label="Theme">
      <DropdownMenu.RadioGroup value={theme} onValueChange={select}>
        {Object.entries(options).map(([value, { label, Icon }]) =>
          <DropdownMenu.RadioItem key={value} value={value}>
            <Icon aria-hidden="true" />{label}
            <DropdownMenu.ItemIndicator><CheckIcon aria-hidden="true" /></DropdownMenu.ItemIndicator>
          </DropdownMenu.RadioItem>)}
      </DropdownMenu.RadioGroup>
    </DropdownMenu.Content>
  </DropdownMenu.Root>
}

export function ThemeSetting() {
  const { theme, select, temporary } = useContext(Preferences)!
  return <section className="test-settings" aria-labelledby="appearance-title">
    <h2 id="appearance-title">Theme</h2>
    <p aria-live="polite">{temporary ? 'This theme lasts until you reload. Your browser blocked saving.' :
      'Changes save automatically in this browser. System follows your device’s theme.'}</p>
    <div className="mode-options" role="group" aria-labelledby="appearance-title">
      {Object.entries(options).map(([value, { label, Icon }]) =>
        <button type="button" key={value} aria-pressed={theme === value} onClick={() => select(value)}>
          <Icon aria-hidden="true" />{label}
        </button>)}
    </div>
  </section>
}
