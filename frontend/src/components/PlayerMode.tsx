import { useEffect, useState } from 'react'
import * as backend from '../lib/backend'
import { ThemeToggle } from './ThemeToggle'
import type { Mod, Profile, RootMod, VfsStatus } from '../types'

interface Props {
  profile: Profile | null
  mods: Mod[]
  status: VfsStatus
  launching: boolean
  closing: boolean
  actionError: string | null
  onLaunch: () => void
  onCloseGame: () => void
  onDevMode: () => void
  onSwitchPack: () => void
}

export function PlayerMode({
  profile,
  mods,
  status,
  launching,
  closing,
  actionError,
  onLaunch,
  onCloseGame,
  onDevMode,
  onSwitchPack,
}: Props) {
  const [bg, setBg] = useState('')
  const [rootMods, setRootMods] = useState<RootMod[]>([])

  const id = profile?.id ?? ''

  useEffect(() => {
    if (!id) { setBg(''); return }
    let alive = true
    backend.getProfileBackground(id).then(u => { if (alive) setBg(u) }).catch(() => {})
    return () => { alive = false }
  }, [id, profile?.hasBackground])

  useEffect(() => {
    let alive = true
    backend.getRootMods().then(r => { if (alive) setRootMods(r) }).catch(() => {})
    return () => { alive = false }
  }, [id])

  const enabled = mods.filter(m => m.enabled).length
  const total = mods.length
  const updates = mods.filter(m => m.updateAvailable).length
  const rootEnabled = rootMods.filter(r => r.enabled).length

  const isActive = status.state === 'active'

  return (
    <div className="relative h-full w-full overflow-hidden">
      {/* Background */}
      {bg ? (
        <div className="absolute inset-0 bg-cover bg-center scale-105" style={{ backgroundImage: `url(${bg})` }} />
      ) : (
        <div className="absolute inset-0 bg-gradient-to-br from-accent-dim/50 via-surface-0 to-canvas" />
      )}

      {/* Cinematic scrims: bottom-up + left for text, plus purple vignette */}
      <div className="absolute inset-0 bg-gradient-to-t from-surface-0 via-surface-0/45 to-surface-0/10" />
      <div className="absolute inset-0 bg-gradient-to-r from-surface-0/80 via-transparent to-transparent" />
      <div className="absolute inset-0 bg-[radial-gradient(1200px_600px_at_-10%_110%,var(--bloom-1),transparent_55%)]" />

      {/* Top bar (drag region + nav) */}
      <div
        className="relative flex items-center justify-between px-6 h-12"
        style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}
      >
        <span className="text-xs font-semibold tracking-[0.3em] text-text-secondary uppercase">
          Skyrim Mod Loader
        </span>
        <div className="flex items-center gap-2" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
          <ThemeToggle className="bg-surface-1/60 border border-border" />
          <PillButton onClick={onSwitchPack}>Switch pack</PillButton>
          <PillButton onClick={onDevMode} accent>Dev mode</PillButton>
        </div>
      </div>

      {/* Main content */}
      <div className="relative h-[calc(100%-3rem)] flex flex-col justify-end px-12 pb-14">
        <div className="max-w-3xl">
          <p className="text-xs font-semibold uppercase tracking-[0.35em] text-accent-bright mb-3 [text-shadow:0_0_14px_rgba(157,77,255,0.4)] light:[text-shadow:none]">
            Ready to play
          </p>
          <h1 className="text-7xl font-bold tracking-tight text-text-primary drop-shadow-[0_2px_20px_rgba(0,0,0,0.6)] light:drop-shadow-none">
            {profile?.name ?? 'No pack'}
          </h1>

          {/* Metrics */}
          <div className="flex flex-wrap gap-3 mt-9">
            <Metric label="Mods enabled" value={`${enabled}`} sub={`of ${total}`} />
            <Metric label="Game Root mods" value={String(rootEnabled)} />
            <Metric label="Updates" value={String(updates)} accent={updates > 0} />
          </div>

          {/* Play */}
          <div className="mt-10 flex items-center gap-5">
            {isActive ? (
              <button
                onClick={onCloseGame}
                disabled={closing}
                className="px-10 py-4 rounded-xl text-lg font-bold bg-danger/90 hover:bg-danger text-white shadow-xl transition-all disabled:opacity-60 flex items-center gap-3"
              >
                {closing && <Spinner />}
                {closing ? 'Closing…' : 'Close Game'}
              </button>
            ) : (
              <button
                onClick={onLaunch}
                disabled={launching}
                className="px-14 py-4 rounded-xl text-lg font-bold bg-accent text-white shadow-glow-lg transition-all hover:bg-accent-bright hover:scale-[1.03] active:scale-100 disabled:opacity-60 flex items-center gap-3"
              >
                {launching ? <Spinner /> : <PlayGlyph />}
                {launching ? 'Launching…' : 'Play'}
              </button>
            )}
            <StatusPill state={status.state} pids={status.injectedPids} />
          </div>

          {actionError && (
            <div className="mt-4 max-w-xl px-4 py-2 rounded-lg bg-danger/15 border border-danger/40 text-sm text-danger font-mono whitespace-pre-wrap break-all">
              {actionError}
            </div>
          )}
        </div>
      </div>
    </div>
  )
}

function PillButton({
  onClick,
  disabled,
  accent,
  children,
}: {
  onClick: () => void
  disabled?: boolean
  accent?: boolean
  children: React.ReactNode
}) {
  return (
    <button
      onClick={onClick}
      disabled={disabled}
      className={[
        'text-xs font-medium px-3.5 py-1.5 rounded-lg border transition-all disabled:opacity-50',
        accent
          ? 'border-accent/50 text-text-primary bg-accent/15 hover:bg-accent/25 hover:border-accent'
          : 'border-border text-text-secondary bg-surface-2 hover:text-text-primary hover:border-accent/40',
      ].join(' ')}
    >
      {children}
    </button>
  )
}

function Metric({ label, value, sub, accent }: { label: string; value: string; sub?: string; accent?: boolean }) {
  return (
    <div className="px-5 py-3.5 rounded-xl bg-surface-1 border border-border min-w-[130px]">
      <div className="flex items-baseline gap-1.5">
        <span className={`text-3xl font-bold leading-none ${accent ? 'text-accent-bright [text-shadow:0_0_14px_rgba(157,77,255,0.45)] light:[text-shadow:none]' : 'text-text-primary'}`}>
          {value}
        </span>
        {sub && <span className="text-sm text-text-muted">{sub}</span>}
      </div>
      <div className="text-xs text-text-secondary mt-1.5 uppercase tracking-wider">{label}</div>
    </div>
  )
}

function StatusPill({ state, pids }: { state: VfsStatus['state']; pids: number[] }) {
  const label = {
    stopped: 'Ready to launch',
    ready: 'Mods staged',
    active: 'Running',
    error: 'Error',
  }[state]
  const dot = {
    stopped: 'bg-text-muted',
    ready: 'bg-success',
    active: 'bg-success animate-pulse',
    error: 'bg-danger',
  }[state]
  return (
    <span className="flex items-center gap-2 text-sm text-text-secondary">
      <span className={`w-2 h-2 rounded-full ${dot}`} />
      {label}
      {state === 'active' && pids.length > 0 && (
        <span className="text-text-muted text-xs font-mono">PID {pids.join(', ')}</span>
      )}
    </span>
  )
}

function PlayGlyph() {
  return (
    <svg width="18" height="18" viewBox="0 0 12 12" fill="currentColor">
      <path d="M3 2.2v7.6a.4.4 0 0 0 .61.34l6-3.8a.4.4 0 0 0 0-.68l-6-3.8A.4.4 0 0 0 3 2.2Z" />
    </svg>
  )
}

function Spinner() {
  return (
    <svg className="animate-spin" width="18" height="18" viewBox="0 0 12 12" fill="none">
      <circle cx="6" cy="6" r="4.5" stroke="currentColor" strokeWidth="1.5" strokeDasharray="14 7" />
    </svg>
  )
}
