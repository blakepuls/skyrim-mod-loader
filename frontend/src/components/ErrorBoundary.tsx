import { Component, type ReactNode } from 'react'

interface Props {
  children: ReactNode
}

interface State {
  error: Error | null
}

/**
 * Top-level crash guard. A render-time exception anywhere in the tree (e.g. a
 * malformed FOMOD config from a freshly-downloaded mod) would otherwise unmount
 * the whole app and leave the Wails window blank with no way out. Catch it here
 * and show a recoverable error screen instead.
 */
export class ErrorBoundary extends Component<Props, State> {
  state: State = { error: null }

  static getDerivedStateFromError(error: Error): State {
    return { error }
  }

  componentDidCatch(error: Error, info: { componentStack: string }) {
    // Surface the stack in the dev console / Wails log for diagnosis.
    console.error('Unhandled UI error:', error, info.componentStack)
  }

  render() {
    if (!this.state.error) return this.props.children
    return (
      <div className="h-full w-full bg-surface-0 text-text-primary flex items-center justify-center p-6">
        <div className="max-w-lg w-full bg-surface-1 border border-border rounded-xl p-6 shadow-2xl">
          <h1 className="text-base font-semibold text-danger">Something went wrong</h1>
          <p className="text-sm text-text-secondary mt-2">
            The app hit an unexpected error and stopped rendering. Your mods and
            packs are safe — this is only a display problem. Reloading the window
            usually clears it.
          </p>
          <pre className="mt-3 max-h-40 overflow-auto rounded bg-black/30 light:bg-black/5 border border-border p-2 text-[11px] font-mono text-text-muted whitespace-pre-wrap break-all">
            {this.state.error.message || String(this.state.error)}
          </pre>
          <div className="mt-4 flex items-center gap-2">
            <button
              onClick={() => window.location.reload()}
              className="px-4 py-1.5 text-sm font-medium bg-accent text-white rounded hover:bg-accent-bright transition-colors"
            >
              Reload
            </button>
            <button
              onClick={() => this.setState({ error: null })}
              className="px-4 py-1.5 text-sm border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors"
            >
              Try to continue
            </button>
          </div>
        </div>
      </div>
    )
  }
}
