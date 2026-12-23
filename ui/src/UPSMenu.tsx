import { useRef } from 'react'
import { DropdownMenu } from 'radix-ui'
import { Button } from '@radix-ui/themes'
import { ChevronDownIcon } from '@radix-ui/react-icons'

type Action = () => void

export default function UPSMenu({ name, rename, dates, features, driver, forget }: {
  name: string; rename?: Action; dates?: Action; features?: Action; driver?: Action; forget?: Action
}) {
  const trigger = useRef<HTMLButtonElement>(null)
  const selection = useRef<Action | undefined>(undefined)
  return <DropdownMenu.Root modal={false}>
    <DropdownMenu.Trigger asChild>
      <Button ref={trigger} type="button" className="secondary-action" aria-label={'Edit ' + name}>
        Edit <ChevronDownIcon aria-hidden="true" />
      </Button>
    </DropdownMenu.Trigger>
    <DropdownMenu.Portal>
      <DropdownMenu.Content className="ups-edit-menu" aria-label={'Edit ' + name} align="end" sideOffset={6} collisionPadding={10}
        onCloseAutoFocus={event => {
          // Let EditDialog capture the persistent row button as its return target.
          const open = selection.current
          if (!open) return
          selection.current = undefined
          event.preventDefault()
          trigger.current?.focus({ preventScroll: true })
          open()
        }}>
        <DropdownMenu.Item disabled={!rename} onSelect={() => { selection.current = rename }}>Edit display name</DropdownMenu.Item>
        <DropdownMenu.Item disabled={!dates} onSelect={() => { selection.current = dates }}>Edit dates</DropdownMenu.Item>
        {features && <DropdownMenu.Item onSelect={() => { selection.current = features }}>Supported features</DropdownMenu.Item>}
        {driver && <DropdownMenu.Item onSelect={() => { selection.current = driver }}>USB driver settings</DropdownMenu.Item>}
        {forget && <>
          <DropdownMenu.Separator className="settings-divider" />
          <DropdownMenu.Item onSelect={() => { selection.current = forget }}>Remove saved details</DropdownMenu.Item>
        </>}
      </DropdownMenu.Content>
    </DropdownMenu.Portal>
  </DropdownMenu.Root>
}
