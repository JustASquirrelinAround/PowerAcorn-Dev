import { flushSync } from 'react-dom'
import { Button } from '@radix-ui/themes'
import { useLayoutEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'

type Step = { title: string; fields: ReactNode; blocked?: boolean; onNext?: (form: HTMLFormElement) => void }

export default function StepForm({ steps, busy, error, actions, onSubmit, className = '', onBack, onAdvance }: {
  steps: Step[]
  busy: boolean
  error?: string
  actions: ReactNode
  onSubmit: (event: FormEvent<HTMLFormElement>) => void
  className?: string
  onBack?: () => void
  onAdvance?: (form: HTMLFormElement) => void
}) {
  const [index, setIndex] = useState(0)
  const heading = useRef<HTMLHeadingElement>(null)
  const previous = useRef(0)
  const current = steps[index]
  const last = index === steps.length - 1
  useLayoutEffect(() => {
    if (previous.current === index) return
    previous.current = index
    heading.current?.focus({ preventScroll: true })
    heading.current?.closest('.edit-dialog')?.scrollTo(0, 0)
  }, [index])

  function advance(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy || current.blocked) return
    // Keep values mounted for Back and FormData. Future required fields must
    // not block Next, and Enter must never skip the final confirmation.
    const panels = event.currentTarget.querySelectorAll(':scope > .step-fields')
    for (let i = 0; i <= index; i++) {
      const invalid = panels[i].querySelector<HTMLInputElement>('input:invalid,textarea:invalid,select:invalid')
      if (invalid || steps[i].blocked) {
        if (i !== index) flushSync(() => { onBack?.(); setIndex(i) })
        invalid?.reportValidity()
        return
      }
    }
    if (last) onSubmit(event)
    else {
      current.onNext?.(event.currentTarget)
      onAdvance?.(event.currentTarget)
      setIndex(index + 1)
    }
  }

  return <form noValidate className={'name-editor step-form ' + className} onSubmit={advance}>
    {steps.length > 1 && <div className="step-progress">
      <h3 ref={heading} tabIndex={-1}><span>Step {index + 1} of {steps.length}</span>{current.title}</h3>
      <div aria-hidden="true">{steps.map((step, i) => <i key={step.title} data-filled={i <= index} />)}</div>
    </div>}
    {steps.map((step, i) => <div key={step.title} className="step-fields" hidden={index !== i}>{step.fields}</div>)}
    {error && <p className="feedback-error" role="alert">{error}</p>}
    <div className="step-actions">
      {index > 0 && <Button type="button" variant="ghost" className="secondary-action" disabled={busy}
        onClick={() => { onBack?.(); setIndex(index - 1) }}>Back</Button>}
      {last ? actions : <Button type="submit" className="action" disabled={busy || current.blocked}>Next</Button>}
    </div>
  </form>
}
