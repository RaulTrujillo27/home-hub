import { Component, type ReactNode } from 'react'
import { QueryErrorResetBoundary } from '@tanstack/react-query'
import { Button } from '../../ui/Button'

type Props = { name: string; onReset: () => void; children: ReactNode }
type State = { failed: boolean }

class Boundary extends Component<Props, State> {
  state: State = { failed: false }

  static getDerivedStateFromError(): State {
    return { failed: true }
  }

  retry = () => {
    this.props.onReset()
    this.setState({ failed: false })
  }

  render() {
    if (!this.state.failed) return this.props.children
    return (
      <div role="alert" className="flex flex-col gap-3">
        <p className="text-slate-700">{`No se ha podido mostrar «${this.props.name}».`}</p>
        <Button variant="secondary" onClick={this.retry} className="self-start">Reintentar</Button>
      </div>
    )
  }
}

/** One widget failing (even unexpectedly) never takes the panel down. */
export function WidgetBoundary({ name, children }: { name: string; children: ReactNode }) {
  return (
    <QueryErrorResetBoundary>
      {({ reset }) => (
        <Boundary name={name} onReset={reset}>
          {children}
        </Boundary>
      )}
    </QueryErrorResetBoundary>
  )
}
