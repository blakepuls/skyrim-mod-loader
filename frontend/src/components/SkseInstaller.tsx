import { useCallback, useEffect, useState } from 'react'
import * as backend from '../lib/backend'
import type { SkseSetup } from '../types'

interface Props {
  /** Called after a successful install so the parent can refresh config. */
  onInstalled?: () => void
}

type Phase = 'loading' | 'idle' | 'installing' | 'done' | 'error'

export function SkseInstaller({ onInstalled }: Props) {
  const [setup, setSetup] = useState<SkseSetup | null>(null)
  const [phase, setPhase] = useState<Phase>('loading')
  const [error, setError] = useState<string | null>(null)

  const refresh = useCallback(async () => {
    setPhase('loading')
    setError(null)
    try {
      const s = await backend.getSkseSetup()
      setSetup(s)
      setPhase(s.installed ? 'done' : 'idle')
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
      await backend.installSkse()
      await backend.getSkseSetup().then(setSetup)
      setPhase('done')
      onInstalled?.()
    } catch (e) {
      setError(String(e))
      setPhase('error')
    }
  }, [onInstalled])

  const installed = Boolean(setup?.installed) || phase === 'done'
  const canInstall = Boolean(setup?.detected) && !installed

  return (
    <section className="border-t border-border pt-4 space-y-2">
      <div className="flex items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <h3 className="text-sm font-medium text-text-primary">SKSE</h3>
          <StatusWord
            tone={installed ? 'ok' : phase === 'error' ? 'error' : 'warn'}
            label={installed ? 'installed' : phase === 'error' ? 'failed' : 'not installed'}
          />
        </div>
        {canInstall && (
          <button
            onClick={install}
            disabled={phase === 'installing' || phase === 'loading'}
            className="shrink-0 px-2.5 py-1.5 text-xs font-medium border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors disabled:opacity-50 flex items-center gap-1.5"
          >
            {phase === 'installing' && <Spinner />}
            {phase === 'installing' ? 'Installing…' : 'Download & Install'}
          </button>
        )}
      </div>

      <p className="text-xs text-text-muted">
        Skyrim Script Extender — required by most gameplay mods.
      </p>

      {installed ? (
        <>
          <p className="text-xs text-text-secondary" title={setup?.loaderPath}>
            SKSE <span className="font-mono text-text-primary">{setup?.recommendedBuild}</span> for Skyrim{' '}
            <span className="font-mono text-text-primary">{setup?.gameVersion}</span>{' '}
            <span className="text-text-muted">({setup?.branch})</span>
          </p>
          {setup && setup.deployed === false && (
            <p className="text-xs text-text-muted">
              Off for the current pack — toggle <span className="text-text-secondary">SKSE</span> in the
              Game Root tab to enable it here.
            </p>
          )}
        </>
      ) : !setup?.detected ? (
        <p className="text-xs text-text-secondary">
          Set a valid Game Path in Settings and click <span className="text-text-primary">Save</span> —
          then SKSE can be installed automatically.
        </p>
      ) : (
        <p className="text-xs text-text-secondary">
          Detected Skyrim <span className="font-mono text-text-primary">{setup.gameVersion}</span>{' '}
          <span className="text-text-muted">({setup.branch})</span> → SKSE{' '}
          <span className="font-mono text-text-primary">{setup.recommendedBuild}</span>
        </p>
      )}

      {!installed && setup?.note && <p className="text-xs text-text-muted">{setup.note}</p>}

      {phase === 'installing' && (
        <p className="text-xs text-text-muted">
          Downloading from skse.silverlock.org and extracting into the game folder. This can take a
          minute. No files in your Data folder are touched.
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
                open the download page
              </button>{' '}
              and extract it into your game folder manually.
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
