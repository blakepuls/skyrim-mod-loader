import { useState } from 'react'
import { useRootMods } from '../hooks/useRootMods'
import * as backend from '../lib/backend'
import type { RootFileEntry, RootMod } from '../types'

export function RootList() {
  const { rootMods, scan, loading, error, busy, refresh, setEnabled, restoreVanilla } = useRootMods()
  const [adding, setAdding] = useState(false)
  const [addError, setAddError] = useState<string | null>(null)

  const enabledCount = rootMods.filter(m => m.enabled).length
  const foreignCount = scan.filter(e => e.class === 'foreign').length
  const disabled = busy || adding

  async function handleAdd() {
    setAdding(true)
    setAddError(null)
    try {
      const installed = await backend.browseForRootMod()
      if (installed) await refresh()
    } catch (e) {
      setAddError(String(e))
    } finally {
      setAdding(false)
    }
  }

  return (
    <div className="flex h-full">
      {/* Left: root mod list */}
      <div className="w-[420px] border-r border-border flex flex-col shrink-0">
        <div className="flex items-center justify-between px-3 py-2 border-b border-border shrink-0">
          <span className="text-xs font-medium text-text-secondary uppercase tracking-wider">
            Game Root
          </span>
          <div className="flex items-center gap-2">
            <span className="text-xs text-text-muted">{enabledCount}/{rootMods.length} enabled</span>
            <button
              onClick={handleAdd}
              disabled={disabled}
              title="Pick an ENB / ReShade / preloader archive to add to the game folder"
              className="text-xs text-text-secondary hover:text-text-primary border border-border hover:border-text-secondary rounded px-2 py-0.5 transition-colors disabled:opacity-50"
            >
              Add files…
            </button>
            <button
              onClick={refresh}
              title="Rescan root mods and the game folder"
              className="text-xs text-text-secondary hover:text-text-primary border border-border hover:border-text-secondary rounded px-2 py-0.5 transition-colors"
            >
              Scan
            </button>
          </div>
        </div>

        {/* Column labels — mirrors the Mods list so the two read the same */}
        <div className="flex items-center gap-3 px-3 py-1 border-b border-border shrink-0">
          <span className="w-4 shrink-0" />
          <span className="text-xs text-text-muted flex-1">Name</span>
          <span className="text-xs text-text-muted w-16 text-right">Files</span>
        </div>

        <div className="flex-1 overflow-y-auto px-2 py-1 space-y-0.5">
          {rootMods.map(m => (
            <RootRow key={m.id} mod={m} disabled={disabled} onToggle={en => setEnabled(m.id, en)} />
          ))}

          {rootMods.length === 0 && (
            <div className="py-12 px-4 text-center text-text-muted text-sm space-y-2">
              <p>No game-root mods yet.</p>
              <p>
                <span className="text-text-secondary">Drag an ENB, ReShade, or preloader archive
                onto this window</span> while this tab is open — or use <span className="text-text-secondary">Add
                files…</span> above. They deploy into your game folder (next to SkyrimSE.exe), not into Data.
              </p>
              {(error || addError) && (
                <p className="text-warning font-mono text-xs whitespace-pre-wrap break-all">{error || addError}</p>
              )}
            </div>
          )}

          {rootMods.length > 0 && addError && (
            <p className="text-warning font-mono text-xs whitespace-pre-wrap break-all px-2 py-1">{addError}</p>
          )}
        </div>

        {/* Restore-vanilla footer */}
        <div className="border-t border-border px-3 py-2 shrink-0">
          <button
            onClick={() => {
              if (window.confirm('Remove ALL deployed root files and restore your game folder to vanilla?\n\nThis turns every root mod OFF (they stay installed, just un-deployed) so the next launch won’t redeploy them. In-game ENB/ReShade tweaks are synced back first.')) {
                restoreVanilla()
              }
            }}
            disabled={disabled}
            className="w-full text-xs text-text-secondary hover:text-danger border border-border hover:border-danger/50 rounded px-2 py-1.5 transition-colors disabled:opacity-50"
            title="Un-deploy every root file and restore backed-up vanilla files"
          >
            Restore vanilla game folder
          </button>
        </div>
      </div>

      {/* Right: what's actually in the game folder */}
      <div className="flex-1 flex flex-col min-w-0">
        <div className="flex items-center justify-between px-3 py-2 border-b border-border shrink-0">
          <span className="text-xs font-medium text-text-secondary uppercase tracking-wider">
            In your game folder
          </span>
          {foreignCount > 0 && (
            <span className="text-xs text-warning">{foreignCount} unmanaged</span>
          )}
        </div>
        <div className="flex-1 overflow-y-auto p-2 space-y-0.5">
          {loading && <p className="text-xs text-text-muted px-2 py-2">Scanning…</p>}
          {scan.map(e => (
            <RootScanRow key={e.name} entry={e} />
          ))}
          {!loading && scan.length === 0 && (
            <p className="text-xs text-text-muted px-2 py-2">Set your game path in Settings to scan the game folder.</p>
          )}
        </div>
        <div className="border-t border-border px-3 py-1.5 shrink-0 flex items-center gap-3 text-[11px] text-text-muted">
          <Legend color="bg-accent" label="managed" />
          <Legend color="bg-text-muted" label="vanilla" />
          <Legend color="bg-warning" label="foreign" />
        </div>
      </div>
    </div>
  )
}

function RootRow({ mod, disabled, onToggle }: { mod: RootMod; disabled: boolean; onToggle: (e: boolean) => void }) {
  // SKSE is required infra: it stays toggleable per pack (so a pack can be
  // vanilla / no-SKSE) but is pinned and badged so its role is obvious.
  return (
    <div
      className={[
        'flex items-center gap-3 px-3 py-2 rounded select-none border',
        'transition-colors duration-100',
        mod.system
          ? 'bg-surface-2/40 border-border/60 hover:bg-surface-2'
          : 'bg-surface-1 border-transparent hover:bg-surface-2 hover:border-border',
        !mod.enabled ? 'opacity-50' : '',
      ].join(' ')}
    >
      {/* Enable toggle — same control the Mods list uses. */}
      <button
        onClick={() => { if (!disabled) onToggle(!mod.enabled) }}
        disabled={disabled}
        title={mod.system ? 'Required for script-extender mods (SKSE). Turn off for a vanilla/no-SKSE pack.' : undefined}
        className={[
          'w-4 h-4 rounded-sm border shrink-0 flex items-center justify-center transition-colors disabled:opacity-50',
          mod.enabled
            ? 'bg-accent border-accent text-white'
            : 'bg-transparent border-border text-transparent hover:border-text-secondary',
        ].join(' ')}
        aria-label={mod.enabled ? 'Disable root mod' : 'Enable root mod'}
      >
        {mod.enabled && <CheckIcon />}
      </button>

      <span className="flex-1 min-w-0 flex items-center gap-1.5">
        <span className={['text-sm truncate', mod.enabled ? 'text-text-primary' : 'text-text-secondary'].join(' ')}>
          {mod.name}
        </span>
        {mod.system && (
          <span className="shrink-0 text-[10px] uppercase tracking-wide text-text-muted border border-border/70 rounded px-1 py-px">
            required
          </span>
        )}
      </span>
      <span className="text-xs text-text-muted w-16 text-right shrink-0">{mod.fileCount} files</span>
    </div>
  )
}

function RootScanRow({ entry }: { entry: RootFileEntry }) {
  const color =
    entry.class === 'managed' ? 'bg-accent' : entry.class === 'vanilla' ? 'bg-text-muted' : 'bg-warning'
  return (
    <div className="flex items-center gap-2 px-2 py-1 rounded hover:bg-surface-2">
      <span className={['w-1.5 h-1.5 rounded-full shrink-0', color].join(' ')} />
      <span className={['text-sm truncate flex-1', entry.class === 'vanilla' ? 'text-text-muted' : 'text-text-primary'].join(' ')}>
        {entry.name}{entry.isDir ? '\\' : ''}
      </span>
      {entry.owner && <span className="text-xs text-accent/80 truncate max-w-[40%]">{entry.owner}</span>}
    </div>
  )
}

function Legend({ color, label }: { color: string; label: string }) {
  return (
    <span className="flex items-center gap-1">
      <span className={['w-1.5 h-1.5 rounded-full', color].join(' ')} />
      {label}
    </span>
  )
}

function CheckIcon() {
  return (
    <svg width="10" height="10" viewBox="0 0 10 10" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
      <polyline points="1.5,5 4,8 8.5,2" />
    </svg>
  )
}
