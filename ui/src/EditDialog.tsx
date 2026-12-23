import { Button, Heading, Theme } from '@radix-ui/themes'
import { Dialog, AlertDialog } from 'radix-ui'
import { useRef, type ReactNode } from 'react'

type Props = {
  title: string
  children: ReactNode
  close: () => void
  busy?: boolean
  confirmation?: ReactNode
}

export default function EditDialog({ title, children, close, busy = false, confirmation }: Props) {
  const heading = useRef<HTMLHeadingElement>(null)
  const opener = useRef(document.activeElement)
  const { Root, Portal, Overlay, Content, Title } = confirmation ? AlertDialog : Dialog
  const Dismiss = confirmation ? AlertDialog.Cancel : Dialog.Close

  return <Root open onOpenChange={open => { if (!open && !busy) close() }}>
    <Portal>
      <Overlay className="editor-shade" />
      <Theme asChild>
        <Content className="edit-dialog notice"
          {...(!confirmation && { 'aria-describedby': undefined })}
          onPointerDownOutside={event => event.preventDefault()}
          onEscapeKeyDown={event => { if (busy) event.preventDefault() }}
          onOpenAutoFocus={event => {
            event.preventDefault()
            heading.current?.focus()
          }}
          onCloseAutoFocus={event => {
            event.preventDefault()
            // A follow-up editor or another page may already have focus.
            if (document.activeElement !== document.body) return
            if (opener.current instanceof HTMLElement && opener.current.isConnected) opener.current.focus()
            if (document.activeElement === document.body) document.getElementById('workspace')?.focus({ preventScroll: true })
          }}>
          <div className="dialog-heading">
            <Title asChild><Heading as="h2" ref={heading} tabIndex={-1}>{title}</Heading></Title>
            <Dismiss asChild><Button type="button" variant="ghost" className="secondary-action" disabled={busy}>Close</Button></Dismiss>
          </div>
          {confirmation && <AlertDialog.Description>{confirmation}</AlertDialog.Description>}
          {children}
        </Content>
      </Theme>
    </Portal>
  </Root>
}
