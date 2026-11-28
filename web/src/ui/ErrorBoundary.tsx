import { Component, type ReactNode } from 'react'

type Props = { children: ReactNode }
type State = { error: Error | null }

export class ErrorBoundary extends Component<Props, State> {
  state: State = { error: null }

  static getDerivedStateFromError(error: Error): State {
    return { error }
  }

  render() {
    if (this.state.error) {
      return (
        <main role="alert" className="mx-auto flex min-h-dvh max-w-md flex-col items-center justify-center gap-4 p-6 text-center">
          <h1 className="text-2xl font-bold">Algo ha fallado</h1>
          <p className="text-slate-600">Ha ocurrido un error inesperado. Prueba a recargar la página.</p>
          <button
            type="button"
            onClick={() => window.location.reload()}
            className="min-h-11 rounded-xl bg-brand-600 px-6 font-semibold text-white active:bg-brand-700"
          >
            Recargar
          </button>
        </main>
      )
    }
    return this.props.children
  }
}
