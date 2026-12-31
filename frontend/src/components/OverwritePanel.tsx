import { useCallback, useEffect, useState } from 'react'
import * as backend from '../lib/backend'
import type { OverwriteInfo } from '../types'

interface Props {
  /** Called after converting to a mod, so the mod list can refresh. */
  onChanged?: () => void
}

// OverwritePanel surfaces the active pack's captured Data writes (tool/game
// output the VFS redirected here instead of the real game folder) and lets the
// user open, clear, or promote them to a managed mod.
export function OverwritePanel({ onChanged }: Props) {
  const [info, setInfo] = useState<OverwriteInfo | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [naming, setNaming] = useState(false)
  const [name, setName] = useState('')
  const [copied, setCopied] = useState<string | null>(null)

  const refresh = useCallback(async () => {
    try {
      setInfo(await backend.getOverwriteInfo())
    } catch (e) {
      setError(String(e))
    }
  }, [])

  useEffect(() => { refresh() }, [refresh])

  const clear = useCallback(async () => {
    setBusy(true)
    setError(null)
    try {
      await backend.clearOverwrite()
      await refresh()
    } catch (e) {
      setError(String(e))
    } finally {
      setBusy(false)
    }
  }, [refresh])

  const convert = useCallback(async () => {
    if (!name.trim()) return
    setBusy(true)
    setError(null)
    try {
      await backend.convertOverwriteToMod(name.trim())
      setNaming(false)
      setName('')
      await refresh()
      onChanged?.()
    } catch (e) {
      setError(String(e))
    } finally {
      setBusy(false)
    }
  }, [name, refresh, onChanged])

  const copy = useCallback(async (text: string) => {
    try {
      await navigator.clipboard.writeText(text)
      setCopied(text)
      window.setTimeout(() => setCopied(c => (c === text ? null : c)), 1500)
    } catch (e) {
      setError(String(e))
    }
  }, [])

  const empty = !info || info.empty

  return (
    <section className="border-t border-border pt-4 space-y-2">
      <div className="flex items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <h3 className="text-sm font-medium text-text-primary">Overwrite</h3>
          <span className={`text-xs ${empty ? 'text-text-muted' : 'text-success'}`}>
            · {empty ? 'empty' : `${info!.fileCount} file${info!.fileCount === 1 ? '' : 's'} captured`}
          </span>
        </div>
        <div className="flex items-center gap-2">
          <button
            onClick={() => backend.openOverwriteFolder()}
            className="px-2.5 py-1 text-xs border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors"
          >
            Open folder
          </button>
          {!empty && (
            <>
              <button
                onClick={() => setNaming(n => !n)}
                disabled={busy}
                className="px-2.5 py-1 text-xs border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors disabled:opacity-50"
              >
                Turn into mod
              </button>
              <button
                onClick={clear}
                disabled={busy}
                className="px-2.5 py-1 text-xs border border-border rounded text-text-muted hover:text-danger hover:border-danger/50 transition-colors disabled:opacity-50"
              >
                Clear
              </button>
            </>
          )}
        </div>
      </div>

      <p className="text-xs text-text-muted">
        Files a tool or the game writes into <span className="font-mono">Data\</span> are captured here for
        the current pack — keeping the real game folder and your mods untouched. Generated assets load right
        away, and any generated plugin (e.g. <span className="font-mono">PGPatcher.esp</span>,{' '}
        <span className="font-mono">DynDOLOD.esp</span>) shows up in your load order automatically. Turn
        PGPatcher / FNIS / DynDOLOD / BodySlide output into a proper mod when you're happy with it, or clear it.
      </p>

      {info?.linkPath && (
        <div className="rounded border border-border bg-surface-1 p-2 space-y-1.5">
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs font-medium text-text-secondary">Generator tool output</span>
            <button
              onClick={() => backend.openToolOutputLink()}
              className="px-2 py-0.5 text-xs border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors"
            >
              Open
            </button>
          </div>

          {info.genOutputs?.length ? (
            <div className="space-y-1">
              {info.genOutputs.map(g => (
                <div key={g.path} className="flex items-center justify-between gap-2">
                  <div className="min-w-0">
                    <span className="text-xs text-text-secondary">{g.name}</span>
                    <code className="block text-xs font-mono text-text-primary break-all">{g.path}</code>
                  </div>
                  <button
                    onClick={() => copy(g.path)}
                    className="shrink-0 px-2 py-0.5 text-xs border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors"
                  >
                    {copied === g.path ? 'Copied' : 'Copy'}
                  </button>
                </div>
              ))}
            </div>
          ) : (
            <code className="block text-xs font-mono text-text-primary break-all">{info.linkPath}</code>
          )}

          <p className="text-xs text-text-muted">
            Set each tool's Output Location to its path above (auto-created, one exclusive folder per tool).
            The path follows the active pack, so output stays per-pack isolated and loads in-game
            automatically. For PGPatcher, also set its mod manager to <span className="font-mono">None</span>{' '}
            and launch it from here so it sees your VFS.
          </p>
        </div>
      )}

      {naming && (
        <div className="flex gap-2 pt-1">
          <input
            autoFocus
            value={name}
            onChange={e => setName(e.target.value)}
            onKeyDown={e => { if (e.key === 'Enter') convert() }}
            placeholder="New mod name (e.g. DynDOLOD Output)"
            className="flex-1 bg-surface-1 border border-border rounded px-2 py-1 text-sm text-text-primary"
          />
          <button
            onClick={convert}
            disabled={busy || !name.trim()}
            className="px-3 py-1 text-xs font-semibold rounded bg-accent text-white hover:bg-accent-bright transition-colors disabled:opacity-40"
          >
            Create
          </button>
        </div>
      )}

      {error && <p className="text-xs text-danger font-mono break-all whitespace-pre-wrap">{error}</p>}
    </section>
  )
}
