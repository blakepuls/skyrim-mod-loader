import { useCallback, useEffect, useState } from 'react'
import * as backend from '../lib/backend'
import type { EnbSeriesSetup } from '../types'

interface Props {
  onInstalled?: () => void
}

type Phase = 'loading' | 'idle' | 'installing' | 'done' | 'error'

export function EnbSeriesInstaller({ onInstalled }: Props) {
  const [setup, setSetup] = useState<EnbSeriesSetup | null>(null)
  const [phase, setPhase] = useState<Phase>('loading')
  const [error, setError] = useState<string | null>(null)

  const refresh = useCallback(async () => {
    setPhase('loading')
    setError(null)
    try {
      const s = await backend.getEnbSeriesSetup()
      setSetup(s)
      setPhase(s.installed && s.deployed ? 'done' : 'idle')
    } catch (e) {
      setError(String(e))
      setPhase('error')
    }
  }, [])

  useEffect(() => {
    refresh()
  }, [refresh])

  const install = useCallback(async () => {
    setPhase('installing')
    setError(null)
    try {
      await backend.installEnbSeries()
      const s = await backend.getEnbSeriesSetup()
      setSetup(s)
      setPhase('done')
      onInstalled?.()
    } catch (e) {
      setError(String(e))
      setPhase('error')
    }
  }, [onInstalled])

  const installed = Boolean(setup?.installed && setup?.deployed)
  const buttonLabel = setup?.installed && !setup?.deployed ? 'Deploy ENBSeries' : 'Download & Install'

  return (
    <section className="border-t border-border pt-4 space-y-2">
      <div className="flex items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <h3 className="text-sm font-medium text-text-primary">ENBSeries</h3>
          <StatusWord
            tone={installed ? 'ok' : phase === 'error' ? 'error' : 'warn'}
            label={installed ? 'installed' : phase === 'error' ? 'failed' : 'not installed'}
          />
        </div>
        {!installed && (
          <button
            onClick={install}
            disabled={phase === 'installing' || phase === 'loading'}
            className="shrink-0 px-2.5 py-1.5 text-xs font-medium border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors disabled:opacity-50 flex items-center gap-1.5"
          >
            {phase === 'installing' && <Spinner />}
            {phase === 'installing' ? 'Installing…' : buttonLabel}
          </button>
        )}
      </div>

      <p className="text-xs text-text-muted">
        Official wrapper DLLs for ENB graphics. Presets stay managed from the Game Root tab.
      </p>

      {installed ? (
        <p className="text-xs text-text-secondary" title={setup?.files?.join(', ')}>
          ENBSeries <span className="font-mono text-text-primary">{setup?.version}</span> deployed
          {setup?.files?.length ? <span className="text-text-muted"> · {setup.files.length} files</span> : null}
        </p>
      ) : (
        <>
          {setup?.version && (
            <p className="text-xs text-text-secondary">
              Latest detected: <span className="font-mono text-text-primary">{setup.version}</span>
            </p>
          )}

          {setup?.directInstalled && !setup.deployed && (
            <p className="text-xs text-warning">
              ENB wrapper files already exist in the game folder but are not managed by this pack.
            </p>
          )}

          {setup?.installed && !setup.deployed && (
            <p className="text-xs text-text-secondary">
              The managed root item exists but is off. Deploying will enable it for this pack.
            </p>
          )}

          {setup?.note && <p className="text-xs text-text-muted">{setup.note}</p>}
        </>
      )}

      {phase === 'installing' && (
        <p className="text-xs text-text-muted">
          Downloading from enbdev.com, extracting the wrapper DLLs, and deploying them through Game Root.
        </p>
      )}

      {phase === 'error' && error && (
        <div className="text-xs text-danger font-mono break-all whitespace-pre-wrap">
          {error}
          {setup?.downloadUrl && (
            <div className="mt-1 text-text-secondary font-sans">
              If the automatic download fails, you can{' '}
              <button
                onClick={() => backend.openURL(setup.downloadUrl)}
                className="text-accent hover:underline"
              >
                open the archive
              </button>{' '}
              and drag a preset archive into Game Root separately.
            </div>
          )}
        </div>
      )}
    </section>
  )
}

function StatusWord({ tone, label }: { tone: 'ok' | 'warn' | 'error'; label: string }) {
  const cls = tone === 'ok' ? 'text-success' : tone === 'error' ? 'text-danger' : 'text-warning'
  return <span className={`text-xs ${cls}`}>· {label}</span>
}

function Spinner() {
  return (
    <svg className="animate-spin" width="11" height="11" viewBox="0 0 12 12" fill="none">
      <circle cx="6" cy="6" r="4.5" stroke="currentColor" strokeWidth="1.5" strokeDasharray="14 7" />
    </svg>
  )
}
