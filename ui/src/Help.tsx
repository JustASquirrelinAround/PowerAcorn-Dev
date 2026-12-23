import { Accordion, Collapsible } from 'radix-ui'
import { ChevronRightIcon } from '@radix-ui/react-icons'
import { useRef, useState, type ReactNode } from 'react'
import { flushSync } from 'react-dom'

export default function Help({ title, children, expanded = false, disabled = false, lazy = false, onClose }: {
  title: string; children: ReactNode; expanded?: boolean; disabled?: boolean; lazy?: boolean; onClose?: () => void
}) {
  const [open, setOpen] = useState(expanded)
  const section = useRef<HTMLDivElement>(null)
  return <Collapsible.Root ref={section} className="context-help" open={open} onOpenChange={next => {
    setOpen(next)
    if (!next) onClose?.()
    else requestAnimationFrame(() => {
      // Reveal expanded controls inside the dialog without moving the page
      // or scrolling the trigger out of reach on small screens.
      const panel = section.current
      const dialog = panel?.closest('.edit-dialog')
      if (!panel || !dialog || panel.dataset.state !== 'open') return
      const bounds = panel.getBoundingClientRect()
      const viewport = dialog.getBoundingClientRect()
      dialog.scrollTop += Math.max(0, Math.min(bounds.top - viewport.top - 12, bounds.bottom - viewport.bottom + 12))
    })
  }}>
    <Collapsible.Trigger type="button" disabled={disabled}><span>{title}</span><ChevronRightIcon aria-hidden="true" /></Collapsible.Trigger>
    {/* Keep ordinary fields mounted. Independent sensitive editors opt into lazy mounting. */}
    <Collapsible.Content forceMount={lazy ? undefined : true} onInvalidCapture={() => {
      // Reveal the field before the browser focuses it for native validation.
      if (!open) flushSync(() => setOpen(true))
    }}>{children}</Collapsible.Content>
  </Collapsible.Root>
}

export function Report({ id, title, children, onOpenChange }: {
  id: string; title: string; children: ReactNode; onOpenChange: (open: boolean) => void
}) {
  return <Accordion.Root className="report" type="single" collapsible onValueChange={value => onOpenChange(Boolean(value))}>
    <Accordion.Item className="detail management outage-reports" value={id}>
      <Accordion.Header asChild>
        <h3><Accordion.Trigger><ChevronRightIcon aria-hidden="true" /><span id={id}>{title}</span></Accordion.Trigger></h3>
      </Accordion.Header>
      <Accordion.Content>{children}</Accordion.Content>
    </Accordion.Item>
  </Accordion.Root>
}

export function NUTConnectionHelp({ remote = false }: { remote?: boolean }) {
  if (remote) return <Help title="Check the remote connection">
    <p>Check the remote NUT server, network route and configured UPS identifier. Verify the trusted CA, client certificate and server name on the PowerAcorn host. Both ends must support mutual TLS.</p>
  </Help>
  return <Help title="Check the connection">
    <p>Check the UPS data cable and make sure the UPS is powered on.</p>
    <p>Try another USB port, then scan again under UPS devices → Add a UPS. Leave the power cables connected.</p>
    <Help title="Advanced connection check">
      <p>On this server, run <code translate="no">upsc -l 127.0.0.1</code> to list the devices Network UPS Tools (NUT) can see. If your UPS appears, check its driver and service under Troubleshooting → Details.</p>
    </Help>
  </Help>
}
