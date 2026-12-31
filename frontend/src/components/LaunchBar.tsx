import { useCallback, useEffect, useRef, useState } from 'react'
import type { Tool, VfsStatus } from '../types'
import { useInjectionLog } from '../hooks/useInjectionLog'
import * as backend from '../lib/backend'
import { ActivityFeed } from './ActivityFeed'

interface Props {
  status: VfsStatus
  launching: boolean
  closing: boolean
  actionError: string | null
  onLaunch: () => void
  onCloseGame: () => void
  /** Open the full tool manager modal. */
  onManageTools?: () => void
}

export function LaunchBar({ status, launching, closing, actionError, onLaunch, onCloseGame, onManageTools }: Props) {
  const isActive = status.state === 'active'
  const [showActivity, setShowActivity] = useState(false)

  // Poll the hook log whenever the panel is open or an injection is live,
  // so the redirect counter stays fresh.
  const log = useInjectionLog(showActivity || isActive)

  return (
    <div className="flex flex-col border-t border-border bg-surface-1 shrink-0">
      {/* Activity feed (live injection log) */}
      {showActivity && <ActivityFeed log={log} />}

      {/* Error banners */}
      {actionError && (
        <div className="px-4 py-2 bg-danger/10 border-b border-danger/30 text-xs text-danger font-mono whitespace-pre-wrap break-all">
          {actionError}
        </div>
      )}
      {status.scanError && (
        <div className="px-4 py-2 bg-warning/10 border-b border-warning/30 text-xs text-warning font-mono whitespace-pre-wrap break-all">
          {status.scanError}
        </div>
      )}

      <div className="flex items-center gap-3 px-4 py-3">
        {/* Status */}
        <div className="flex items-center gap-2 flex-1 min-w-0">
          <StatusDot state={status.state} />
          <span className={`text-sm font-medium ${stateColor(status.state)}`}>
            {stateLabel(status.state)}
          </span>
          {isActive && status.injectedPids.length > 0 && (
            <span className="text-xs text-text-muted">
              PID {status.injectedPids.join(', ')}
            </span>
          )}
          {isActive && log.redirectCount > 0 && (
            <span className="text-xs text-success font-mono">
              · {log.redirectCount.toLocaleString()} files served
            </span>
          )}
        </div>

        {/* Quick-launch tools dropdown */}
        <ToolsMenu onManageTools={onManageTools} />

        {/* Activity toggle */}
        <button
          onClick={() => setShowActivity(s => !s)}
          className={[
            'px-3 py-1.5 rounded border text-sm transition-colors',
            showActivity
              ? 'border-accent/50 text-accent bg-surface-2'
              : 'border-border text-text-secondary hover:text-text-primary hover:border-text-secondary',
          ].join(' ')}
        >
          Activity
        </button>

        {/* Primary action — always reflects the real game state */}
        {isActive ? (
          <button
            onClick={onCloseGame}
            disabled={closing}
            title="Force-closes the running Skyrim process"
            className={[
              'px-5 py-1.5 rounded text-sm font-semibold transition-colors flex items-center gap-2 border',
              !closing
                ? 'bg-danger/15 text-danger border-danger/40 hover:bg-danger/25'
                : 'bg-surface-3 text-text-muted border-border cursor-not-allowed',
            ].join(' ')}
          >
            {closing && <Spinner />}
            {closing ? 'Closing…' : 'Close Game'}
          </button>
        ) : (
          <button
            onClick={onLaunch}
            disabled={launching}
            title="Deploys your mod list and launches Skyrim with VFS injection"
            className={[
              'px-5 py-1.5 rounded text-sm font-semibold transition-colors flex items-center gap-2',
              !launching
                ? 'bg-accent text-white hover:bg-accent-bright'
                : 'bg-surface-3 text-text-muted cursor-not-allowed',
            ].join(' ')}
          >
            {launching && <Spinner />}
            {launching ? 'Launching…' : 'Launch Skyrim'}
          </button>
        )}
      </div>
    </div>
  )
}

// ToolsMenu is the launch-bar quick launcher: a small dropdown that lists the
// registered external tools and launches them inside the VFS with one click.
function ToolsMenu({ onManageTools }: { onManageTools?: () => void }) {
  const [open, setOpen] = useState(false)
  const [tools, setTools] = useState<Tool[]>([])
  const [busyId, setBusyId] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const ref = useRef<HTMLDivElement>(null)

  // Refresh the list each time the menu opens so newly-added tools show up.
  useEffect(() => {
    if (!open) return
    backend.getTools().then(setTools).catch(e => setError(String(e)))
  }, [open])

  // Close on outside click.
  useEffect(() => {
    if (!open) return
    const onDown = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('mousedown', onDown)
    return () => document.removeEventListener('mousedown', onDown)
  }, [open])

  const launch = useCallback(async (t: Tool) => {
    setBusyId(t.id)
    setError(null)
    try {
      await backend.launchTool(t.id)
      setOpen(false)
    } catch (e) {
      setError(String(e))
    } finally {
      setBusyId(null)
    }
  }, [])

  return (
    <div className="relative" ref={ref}>
      <button
        onClick={() => setOpen(o => !o)}
        title="Launch a modding tool (LOOT, xEdit, DynDOLOD, …) inside the VFS"
        className={[
          'px-3 py-1.5 rounded border text-sm transition-colors flex items-center gap-1.5',
          open
            ? 'border-accent/50 text-accent bg-surface-2'
            : 'border-border text-text-secondary hover:text-text-primary hover:border-text-secondary',
        ].join(' ')}
      >
        Tools
        <svg width="9" height="9" viewBox="0 0 10 10" fill="none" className="opacity-70">
          <path d="M2 3.5L5 6.5L8 3.5" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      </button>

      {open && (
        <div className="absolute bottom-full right-0 mb-1.5 w-64 max-h-72 overflow-y-auto rounded border border-border bg-surface-1 shadow-2xl py-1 z-50">
          {error && (
            <div className="px-3 py-1.5 text-[11px] text-danger font-mono break-all whitespace-pre-wrap">{error}</div>
          )}
          {tools.length === 0 ? (
            <div className="px-3 py-2 text-xs text-text-muted">No tools registered yet.</div>
          ) : (
            tools.map(t => (
              <button
                key={t.id}
                onClick={() => launch(t)}
                disabled={t.missing || busyId === t.id}
                className="w-full flex items-center gap-2 px-3 py-1.5 text-left text-sm text-text-secondary hover:text-text-primary hover:bg-surface-2 transition-colors disabled:opacity-40 disabled:cursor-not-allowed"
              >
                {busyId === t.id && <Spinner />}
                <span className="flex-1 truncate">{t.name}</span>
                {t.useVfs && <span className="text-[10px] text-accent">VFS</span>}
                {t.missing && <span className="text-[10px] text-danger">missing</span>}
              </button>
            ))
          )}
          {onManageTools && (
            <>
              <div className="my-1 h-px bg-border" />
              <button
                onClick={() => { setOpen(false); onManageTools() }}
                className="w-full px-3 py-1.5 text-left text-xs text-text-muted hover:text-text-primary hover:bg-surface-2 transition-colors"
              >
                Manage tools…
              </button>
            </>
          )}
        </div>
      )}
    </div>
  )
}

function StatusDot({ state }: { state: VfsStatus['state'] }) {
  const colors: Record<VfsStatus['state'], string> = {
    stopped: 'bg-text-muted',
    ready: 'bg-success',
    active: 'bg-success animate-pulse',
    error: 'bg-danger',
  }
  return <span className={`w-2 h-2 rounded-full shrink-0 ${colors[state]}`} />
}

function stateLabel(state: VfsStatus['state']): string {
  return {
    stopped: 'Ready to launch',
    ready: 'Mods staged — start the game',
    active: 'Running',
    error: 'Error',
  }[state]
}

function stateColor(state: VfsStatus['state']): string {
  return {
    stopped: 'text-text-secondary',
    ready: 'text-success',
    active: 'text-success',
    error: 'text-danger',
  }[state]
}

function Spinner() {
  return (
    <svg className="animate-spin" width="12" height="12" viewBox="0 0 12 12" fill="none">
      <circle cx="6" cy="6" r="4.5" stroke="currentColor" strokeWidth="1.5" strokeDasharray="14 7" />
    </svg>
  )
}
