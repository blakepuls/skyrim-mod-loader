import { useEffect, useRef, useState } from 'react'
import { BatchInstaller } from './BatchInstaller'
import { ConflictViewer } from './ConflictViewer'
import { GameSettings } from './GameSettings'
import { History } from './History'
import { LaunchBar } from './LaunchBar'
import { LoadOrder } from './LoadOrder'
import { ModList } from './ModList'
import { PackSettings } from './PackSettings'
import { RootList } from './RootList'
import { Settings } from './Settings'
import { ThemeToggle } from './ThemeToggle'
import { ToolsModal } from './ToolsModal'
import { useConflicts } from '../hooks/useConflicts'
import * as backend from '../lib/backend'
import type { Mod, Profile, VfsStatus } from '../types'

type Tab = 'mods' | 'loadorder' | 'root' | 'settings' | 'history' | 'install'

interface Props {
  mods: Mod[]
  loading: boolean
  modsError: string | null
  setEnabled: (id: string, enabled: boolean) => void
  reorder: (order: Mod[]) => void
  scan: () => void
  refresh: () => void
  onDeleteMod: (id: string) => void
  onUpdateMod: (id: string) => void
  onReinstallMod: (id: string) => void
  onReconfigureMod: (id: string) => void
  onOpenModPage: (id: string) => void
  // VFS / launch
  status: VfsStatus
  launching: boolean
  closing: boolean
  actionError: string | null
  onLaunch: () => void
  onCloseGame: () => void
  // Navigation
  onPlayerMode: () => void
  onSwitchPack: () => void
  rootFocusToken: number
  // Reports whether the Game Root tab is currently visible, so App can route
  // file drops straight into the game folder.
  onRootViewChange: (active: boolean) => void
  // Pack settings
  profile: Profile | null
  onBackgroundChanged: () => void
}

export function DevMode({
  mods,
  loading,
  modsError,
  setEnabled,
  reorder,
  scan,
  refresh,
  onDeleteMod,
  onUpdateMod,
  onReinstallMod,
  onReconfigureMod,
  onOpenModPage,
  status,
  launching,
  closing,
  actionError,
  onLaunch,
  onCloseGame,
  onPlayerMode,
  onSwitchPack,
  rootFocusToken,
  onRootViewChange,
  profile,
  onBackgroundChanged,
}: Props) {
  const [tab, setTab] = useState<Tab>('mods')
  const [selectedModId, setSelectedModId] = useState<string | null>(null)
  const [showTools, setShowTools] = useState(false)
  const [showPackSettings, setShowPackSettings] = useState(false)
  const [showSettings, setShowSettings] = useState(false)
  const [rootKey, setRootKey] = useState(0) // bump to remount/refresh the Root tab
  const [changeCount, setChangeCount] = useState(0) // uncommitted changes (History badge)

  // Resizable mod-list width — the conflict viewer fills the rest. Persisted so it
  // survives tab switches and leaving Dev mode (localStorage), mirroring History's
  // resizable CHANGES panel.
  const [modListW, setModListW] = useState(() => {
    const v = Number(localStorage.getItem('sml.mods.modListW'))
    return v >= 280 && v <= 1200 ? v : 420
  })
  const mainRef = useRef<HTMLDivElement>(null)
  const [maxModListW, setMaxModListW] = useState(1200)

  const { conflicts, loading: conflictsLoading } = useConflicts(selectedModId)

  const selectedMod = mods.find(m => m.id === selectedModId) ?? null

  // Keep the History badge in sync with the working tree: recompute whenever the mod
  // list changes (toggle/reorder/install/delete) or we leave the History tab (after a
  // commit/checkout the count should drop). Debounced so a burst of toggles on a big
  // pack coalesces into a single status scan instead of one per click.
  useEffect(() => {
    let live = true
    const t = setTimeout(() => {
      backend
        .getPackStatusCount()
        .then(n => live && setChangeCount(n))
        .catch(() => live && setChangeCount(0))
    }, 300)
    return () => {
      live = false
      clearTimeout(t)
    }
  }, [mods, tab])

  useEffect(() => {
    if (rootFocusToken > 0) {
      setTab('root')
      setRootKey(k => k + 1)
    }
  }, [rootFocusToken])

  // Let App route file drops into the game folder while this tab is open.
  useEffect(() => {
    onRootViewChange(tab === 'root')
    return () => onRootViewChange(false)
  }, [tab, onRootViewChange])

  useEffect(() => {
    localStorage.setItem('sml.mods.modListW', String(modListW))
  }, [modListW])

  // Cap the mod-list width to the actual content width so the conflict viewer always
  // keeps a usable minimum, even when the window shrinks.
  useEffect(() => {
    const el = mainRef.current
    if (!el) return
    const HANDLE = 6
    const CONFLICT_MIN = 320
    const recompute = () => {
      const max = Math.max(280, el.clientWidth - HANDLE - CONFLICT_MIN)
      setMaxModListW(max)
      setModListW(w => Math.min(w, max))
    }
    recompute()
    const ro = new ResizeObserver(recompute)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  function startModListResize(e: React.MouseEvent) {
    e.preventDefault()
    const startX = e.clientX
    const startW = modListW
    function move(ev: MouseEvent) {
      setModListW(Math.max(280, Math.min(maxModListW, startW + (ev.clientX - startX))))
    }
    function up() {
      window.removeEventListener('mousemove', move)
      window.removeEventListener('mouseup', up)
    }
    window.addEventListener('mousemove', move)
    window.addEventListener('mouseup', up)
  }

  return (
    <div className="flex flex-col h-full bg-surface-0/70">
      {/* Title bar / top bar */}
      <div
        className="flex items-center justify-between px-4 h-11 border-b border-border bg-surface-1 shrink-0"
        style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}
      >
        <div className="flex items-center gap-3" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
          <span className="text-sm font-semibold text-accent tracking-wide">SKYRIM MOD LOADER</span>
        </div>

        <div className="flex items-center gap-1" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
          {loading && <span className="text-xs text-text-muted mr-2">Loading...</span>}

          <NavButton onClick={onPlayerMode} title="Switch to Player mode">Player</NavButton>
          <NavButton onClick={onSwitchPack} title="Switch pack">Packs</NavButton>
          <NavButton onClick={() => setShowTools(true)} title="Install external tools">Tools</NavButton>

          <span className="w-px h-5 bg-border mx-1.5" />

          <ThemeToggle />
          <IconButton onClick={() => setShowPackSettings(true)} title="Pack settings (background)">
            <ImageIcon />
          </IconButton>
          <IconButton onClick={() => setShowSettings(true)} title="Settings">
            <GearIcon />
          </IconButton>
        </div>
      </div>

      {/* Body: left activity rail + main content */}
      <div className="flex-1 flex overflow-hidden">
        {/* VSCode-style left navigation rail */}
        <nav className="w-[72px] shrink-0 border-r border-border bg-surface-1 flex flex-col py-2 gap-1">
          {NAV_ITEMS.map(item => (
            <RailButton
              key={item.id}
              active={tab === item.id}
              onClick={() => setTab(item.id)}
              label={item.label}
              icon={item.icon}
              badge={item.id === 'history' ? changeCount : 0}
            />
          ))}
        </nav>

        {/* Main content */}
        <div ref={mainRef} className="flex-1 flex overflow-hidden">
        {tab === 'mods' ? (
          <>
            {/* Mod list - left panel (resizable; width persisted across navigations) */}
            <div style={{ width: Math.min(modListW, maxModListW) }} className="flex flex-col shrink-0 min-w-0">
              <ModList
                mods={mods}
                selectedModId={selectedModId}
                onSelect={id => setSelectedModId(id === selectedModId ? null : id)}
                onToggle={setEnabled}
                onReorder={reorder}
                onScan={scan}
                onDelete={onDeleteMod}
                onUpdate={onUpdateMod}
                onReinstall={onReinstallMod}
                onReconfigure={onReconfigureMod}
                onOpenPage={onOpenModPage}
                scanError={modsError ?? status.scanError}
              />
            </div>

            {/* Drag handle: resize mod list vs conflict viewer */}
            <div
              onMouseDown={startModListResize}
              title="Drag to resize"
              className="w-1.5 shrink-0 cursor-col-resize bg-border/60 hover:bg-accent transition-colors"
            />

            {/* Conflict viewer - right panel */}
            <div className="flex-1 flex flex-col min-w-0">
              <ConflictViewer
                selectedMod={selectedMod}
                conflicts={conflicts}
                loading={conflictsLoading}
                allMods={mods}
              />
            </div>
          </>
        ) : tab === 'root' ? (
          <div className="flex-1">
            <RootList key={rootKey} />
          </div>
        ) : tab === 'history' ? (
          <div className="flex-1">
            <History onChanged={refresh} />
          </div>
        ) : tab === 'settings' ? (
          <GameSettings />
        ) : tab === 'install' ? (
          <div className="flex-1 min-h-0">
            <BatchInstaller onInstalled={refresh} />
          </div>
        ) : (
          <div className="flex-1">
            <LoadOrder />
          </div>
        )}
        </div>
      </div>

      {/* Launch bar - bottom */}
      <LaunchBar
        status={status}
        launching={launching}
        closing={closing}
        actionError={actionError}
        onLaunch={onLaunch}
        onCloseGame={onCloseGame}
        onManageTools={() => setShowTools(true)}
      />

      {/* External tools modal */}
      {showTools && (
        <ToolsModal
          onClose={() => setShowTools(false)}
          onChanged={() => {
            refresh()
            setRootKey(k => k + 1)
          }}
        />
      )}

      {/* Pack settings modal (per-pack background, etc.) */}
      {showPackSettings && (
        <PackSettings
          profile={profile}
          onClose={() => setShowPackSettings(false)}
          onChanged={onBackgroundChanged}
        />
      )}

      {/* Settings modal */}
      {showSettings && (
        <Settings
          onClose={() => setShowSettings(false)}
          onSaved={() => {
            refresh()
            setRootKey(k => k + 1)
          }}
        />
      )}
    </div>
  )
}

function NavButton({
  onClick,
  title,
  children,
}: {
  onClick: () => void
  title?: string
  children: React.ReactNode
}) {
  return (
    <button
      onClick={onClick}
      title={title}
      className="px-3 py-1 rounded text-sm text-text-secondary hover:text-text-primary hover:bg-surface-2 transition-colors"
    >
      {children}
    </button>
  )
}

function IconButton({
  onClick,
  title,
  children,
}: {
  onClick: () => void
  title?: string
  children: React.ReactNode
}) {
  return (
    <button
      onClick={onClick}
      title={title}
      className="p-1.5 rounded text-text-muted hover:text-text-primary hover:bg-surface-2 transition-colors"
    >
      {children}
    </button>
  )
}

const NAV_ITEMS: { id: Tab; label: string; icon: React.ReactNode }[] = [
  { id: 'mods', label: 'Mods', icon: <ModsIcon /> },
  { id: 'install', label: 'Install', icon: <InstallIcon /> },
  { id: 'loadorder', label: 'Load Order', icon: <LoadOrderIcon /> },
  { id: 'root', label: 'Game Root', icon: <FolderIcon /> },
  { id: 'history', label: 'History', icon: <ClockIcon /> },
  { id: 'settings', label: 'Game Settings', icon: <SlidersIcon /> },
]

function RailButton({
  active,
  onClick,
  label,
  icon,
  badge = 0,
}: {
  active: boolean
  onClick: () => void
  label: string
  icon: React.ReactNode
  badge?: number
}) {
  return (
    <button
      onClick={onClick}
      title={badge > 0 ? `${label} — ${badge} uncommitted change${badge === 1 ? '' : 's'}` : label}
      className={[
        'relative flex flex-col items-center justify-center gap-1 mx-1.5 py-2 rounded transition-colors',
        active
          ? 'bg-surface-3 text-text-primary'
          : 'text-text-muted hover:text-text-primary hover:bg-surface-2',
      ].join(' ')}
    >
      {/* Active accent bar (VSCode signature) */}
      <span
        className={[
          'absolute left-0 top-1.5 bottom-1.5 w-0.5 rounded-full transition-colors',
          active ? 'bg-accent' : 'bg-transparent',
        ].join(' ')}
      />
      <span className="relative">
        {icon}
        {badge > 0 && (
          <span className="absolute -top-1.5 -right-2 min-w-[16px] h-[16px] px-1 rounded-full bg-accent text-surface-0 text-[10px] font-semibold leading-[16px] text-center">
            {badge > 99 ? '99+' : badge}
          </span>
        )}
      </span>
      <span className="text-[10px] leading-tight text-center">{label}</span>
    </button>
  )
}

function ModsIcon() {
  return (
    <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round">
      <path d="M12 2 2 7l10 5 10-5-10-5Z" />
      <path d="m2 17 10 5 10-5" />
      <path d="m2 12 10 5 10-5" />
    </svg>
  )
}

function InstallIcon() {
  return (
    <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round">
      <path d="M12 3v12" />
      <path d="m7 10 5 5 5-5" />
      <path d="M5 21h14" />
    </svg>
  )
}

function LoadOrderIcon() {
  return (
    <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round">
      <line x1="9" y1="6" x2="20" y2="6" />
      <line x1="9" y1="12" x2="20" y2="12" />
      <line x1="9" y1="18" x2="20" y2="18" />
      <path d="M4 5v3" />
      <path d="M4 12h1.5" />
      <path d="M4 16v3h1.5" />
    </svg>
  )
}

function FolderIcon() {
  return (
    <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round">
      <path d="M4 5h5l2 2.5h9A1 1 0 0 1 21 8.5V18a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1Z" />
    </svg>
  )
}

function ClockIcon() {
  return (
    <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round">
      <circle cx="12" cy="12" r="9" />
      <path d="M12 7v5l3.5 2" />
    </svg>
  )
}

function SlidersIcon() {
  return (
    <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round">
      <line x1="4" y1="8" x2="20" y2="8" />
      <line x1="4" y1="16" x2="20" y2="16" />
      <circle cx="9" cy="8" r="2.2" fill="currentColor" />
      <circle cx="15" cy="16" r="2.2" fill="currentColor" />
    </svg>
  )
}

function ImageIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round">
      <rect x="2" y="3" width="12" height="10" rx="1.5" />
      <circle cx="5.5" cy="6.5" r="1.1" />
      <path d="M2.5 11.5 6 8l2 2 2.5-2.5 3 3" />
    </svg>
  )
}

function GearIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round">
      <circle cx="12" cy="12" r="3" />
      <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z" />
    </svg>
  )
}
