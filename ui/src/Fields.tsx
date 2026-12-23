import type { ComponentProps, ReactNode } from 'react'
import { Checkbox, Select, Switch } from 'radix-ui'
import { CheckIcon, ChevronDownIcon, ChevronUpIcon } from '@radix-ui/react-icons'

type CheckProps = Omit<ComponentProps<typeof Switch.Root>, 'children' | 'asChild'>

export function Check({ onCheckedChange, ...props }: CheckProps) {
  return <Checkbox.Root {...props} className="check" onCheckedChange={value => onCheckedChange?.(value === true)}>
    <Checkbox.Indicator><CheckIcon aria-hidden="true" /></Checkbox.Indicator>
  </Checkbox.Root>
}

export function Toggle(props: CheckProps) {
  return <Switch.Root {...props} className="toggle"><Switch.Thumb /></Switch.Root>
}

type ChoiceProps = Pick<ComponentProps<typeof Select.Root>, 'name' | 'required' | 'disabled' | 'value' | 'defaultValue' | 'onValueChange'> & {
  id?: string
  'aria-describedby'?: string
  placeholder?: string
  children: ReactNode
}

export function Choice({ id, 'aria-describedby': description, placeholder, children, ...props }: ChoiceProps) {
  return <Select.Root {...props}>
    <Select.Trigger id={id} className="choice" aria-describedby={description} data-value={props.value}>
      <Select.Value placeholder={placeholder} />
      <Select.Icon><ChevronDownIcon aria-hidden="true" /></Select.Icon>
    </Select.Trigger>
    <Select.Portal>
      <Select.Content className="choice-menu" position="popper" sideOffset={4} collisionPadding={10}>
        <Select.ScrollUpButton className="choice-scroll"><ChevronUpIcon /></Select.ScrollUpButton>
        <Select.Viewport>{children}</Select.Viewport>
        <Select.ScrollDownButton className="choice-scroll"><ChevronDownIcon /></Select.ScrollDownButton>
      </Select.Content>
    </Select.Portal>
  </Select.Root>
}

export function Option({ value, children }: { value: string; children: ReactNode }) {
  return <Select.Item className="choice-option" value={value} data-value={value}>
    <Select.ItemText>{children}</Select.ItemText>
    <Select.ItemIndicator><CheckIcon aria-hidden="true" /></Select.ItemIndicator>
  </Select.Item>
}
