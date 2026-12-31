import { useCallback, useEffect, useState } from 'react'
import * as backend from '../lib/backend'
import type { InstallableTool, Tool } from '../types'

interface Props {
  /** Called whenever the registered tool set changes, so callers can refresh. */
  onChanged?: () => void
}

type Draft = {
  id: string
  name: string
  kind: string
  exe: string
  args: string
  workingDir: string
  useVfs: boolean
}

const emptyDraft: Draft = { id: '', name: '', kind: '', exe: '', args: '', workingDir: '', useVfs: true }

export function ToolManager({ onChanged }: Props) {
  const [catalog, setCatalog] = useState<InstallableTool[]>([])
  const [tools, setTools] = useState<Tool[]>([])
  const [detected, setDetected] = useState<Tool[]>([])
  const [detecting, setDetecting] = useState(false)
  const [draft, setDraft] = useState<Draft | null>(null)
  const [error, setError] = useState<string | null>(null)

  const refresh = useCallback(async () => {
    try {
      const [c, t] = await Promise.all([backend.getInstallableTools(), backend.getTools()])
      setCatalog(c)
      setTools(t)
    } catch (e) {
      setError(String(e))
    }
  }, [])

  useEffect(() => { refresh() }, [refresh])

  const afterChange = useCallback(async () => {
    await refresh()
    onChanged?.()
  }, [refresh, onChanged])

  const detect = useCallback(async () => {
    setDetecting(true)
    setError(null)
    try {
      setDetected(await backend.detectTools())
    } catch (e) {
      setError(String(e))
    } finally {
      setDetecting(false)
    }
  }, [])

  const addDetected = useCallback(async (t: Tool) => {
    setError(null)
    try {
      await backend.saveTool({ ...t, id: '' })
      setDetected(d => d.filter(x => x.exe !== t.exe))
      await afterChange()
    } catch (e) {
      setError(String(e))
    }
  }, [afterChange])

  const remove = useCallback(async (id: string) => {
    setError(null)
    try {
      await backend.deleteTool(id)
      await afterChange()
    } catch (e) {
      setError(String(e))
    }
  }, [afterChange])

  const saveDraft = useCallback(async () => {
    if (!draft) return
    setError(null)
    try {
      await backend.saveTool(draft)
      setDraft(null)
      await afterChange()
    } catch (e) {
      setError(String(e))
    }
  }, [draft, afterChange])

  const browseExe = useCallback(async () => {
    const path = await backend.browseForToolExe()
    if (!path) return
    setDraft(d => {
      const base = path.replace(/^.*[\\/]/, '').replace(/\.exe$/i, '')
      return d ? { ...d, exe: path, name: d.name || base } : d
    })
  }, [])

  // Registered tools that aren't part of the auto-install catalog (manual adds).
  const catalogKinds = new Set(catalog.map(c => c.kind))
  const customTools = tools.filter(t => !t.kind || !catalogKinds.has(t.kind))

  return (
    <section className="space-y-3">
      <h3 className="text-sm font-medium text-text-primary">Tools</h3>
      <p className="text-xs text-text-muted">
        One-click install for the common modding tools — they run inside the virtual file system, seeing
        the same merged Data folder and load order as the game.
      </p>

      {error && (
        <div className="text-xs text-danger font-mono break-all whitespace-pre-wrap">{error}</div>
      )}

      {/* Auto-install catalog (LOOT, xEdit, DynDOLOD, …) */}
      <div className="space-y-2">
        {catalog.map(c => (
          <InstallerRow key={c.kind} tool={c} onChanged={afterChange} onError={setError} />
        ))}
      </div>

      <Mo2InstanceCard onError={setError} />

      {/* Custom tools (manually added / detected) */}
      <div className="border-t border-border pt-3 space-y-2">
        <div className="flex items-center justify-between">
          <span className="text-xs font-medium text-text-secondary">Custom tools</span>
          <div className="flex items-center gap-2">
            <button
              onClick={detect}
              disabled={detecting}
              className="px-2.5 py-1 text-xs border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors disabled:opacity-50 flex items-center gap-1.5"
            >
              {detecting && <Spinner />}
              {detecting ? 'Scanning…' : 'Auto-detect'}
            </button>
            <button
              onClick={() => setDraft({ ...emptyDraft })}
              className="px-2.5 py-1 text-xs border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors"
            >
              Add tool
            </button>
          </div>
        </div>

        {customTools.length > 0 && (
          <ul className="space-y-1.5">
            {customTools.map(t => (
              <li key={t.id} className="flex items-center gap-2 px-2.5 py-2 rounded border border-border bg-surface-2">
                <div className="flex-1 min-w-0">
                  <div className="flex items-center gap-2">
                    <span className="text-sm text-text-primary truncate">{t.name}</span>
                    {t.useVfs && <Badge tone="accent">VFS</Badge>}
                    {t.missing && <Badge tone="danger">missing</Badge>}
                  </div>
                  <div className="text-[11px] text-text-muted font-mono truncate" title={t.exe}>{t.exe}</div>
                </div>
                <LaunchButton toolId={t.id} disabled={t.missing} onError={setError} />
                <button
                  onClick={() => setDraft({ id: t.id, name: t.name, kind: t.kind, exe: t.exe, args: t.args, workingDir: t.workingDir, useVfs: t.useVfs })}
                  className="shrink-0 px-2 py-1 text-xs border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors"
                >
                  Edit
                </button>
                <button
                  onClick={() => remove(t.id)}
                  title="Remove this tool"
                  className="shrink-0 px-2 py-1 text-xs border border-border rounded text-text-muted hover:text-danger hover:border-danger/50 transition-colors"
                >
                  ✕
                </button>
              </li>
            ))}
          </ul>
        )}

        {/* Detected (not-yet-added) tools */}
        {detected.length > 0 && (
          <ul className="space-y-1.5">
            {detected.map(t => (
              <li key={t.exe} className="flex items-center gap-2 px-2.5 py-2 rounded border border-dashed border-border">
                <div className="flex-1 min-w-0">
                  <span className="text-sm text-text-primary">{t.name}</span>
                  <div className="text-[11px] text-text-muted font-mono truncate" title={t.exe}>{t.exe}</div>
                </div>
                <button
                  onClick={() => addDetected(t)}
                  className="shrink-0 px-3 py-1 text-xs font-medium border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors"
                >
                  Add
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>

      {/* Add/edit form */}
      {draft && (
        <div className="space-y-2 p-3 rounded border border-accent/40 bg-surface-2">
          <div className="text-xs font-medium text-text-primary">{draft.id ? 'Edit tool' : 'Add tool'}</div>
          <Field label="Name">
            <input
              value={draft.name}
              onChange={e => setDraft({ ...draft, name: e.target.value })}
              className="w-full bg-surface-1 border border-border rounded px-2 py-1 text-sm text-text-primary"
              placeholder="My tool"
            />
          </Field>
          <Field label="Executable">
            <div className="flex gap-2">
              <input
                value={draft.exe}
                onChange={e => setDraft({ ...draft, exe: e.target.value })}
                className="flex-1 bg-surface-1 border border-border rounded px-2 py-1 text-sm text-text-primary font-mono"
                placeholder="C:\Tools\Thing.exe"
              />
              <button onClick={browseExe} className="px-2.5 py-1 text-xs border border-border rounded text-text-secondary hover:text-text-primary transition-colors">
                Browse…
              </button>
            </div>
          </Field>
          <Field label="Arguments (optional)">
            <input
              value={draft.args}
              onChange={e => setDraft({ ...draft, args: e.target.value })}
              className="w-full bg-surface-1 border border-border rounded px-2 py-1 text-sm text-text-primary font-mono"
            />
          </Field>
          <Field label="Working dir (optional)">
            <input
              value={draft.workingDir}
              onChange={e => setDraft({ ...draft, workingDir: e.target.value })}
              className="w-full bg-surface-1 border border-border rounded px-2 py-1 text-sm text-text-primary font-mono"
              placeholder="defaults to the executable's folder"
            />
          </Field>
          <label className="flex items-center gap-2 text-xs text-text-secondary cursor-pointer">
            <input type="checkbox" checked={draft.useVfs} onChange={e => setDraft({ ...draft, useVfs: e.target.checked })} />
            Launch inside the VFS (tool sees your merged mods + load order)
          </label>
          <div className="flex justify-end gap-2 pt-1">
            <button onClick={() => setDraft(null)} className="px-3 py-1 text-xs text-text-secondary hover:text-text-primary transition-colors">
              Cancel
            </button>
            <button
              onClick={saveDraft}
              disabled={!draft.name.trim() || !draft.exe.trim()}
              className="px-3 py-1 text-xs font-semibold rounded bg-accent text-white hover:bg-accent-bright transition-colors disabled:opacity-40"
            >
              Save
            </button>
          </div>
        </div>
      )}
    </section>
  )
}

// InstallerRow is one catalog tool, mirroring the SKSE/ENB installer UX: shows
// status and a Download & Install button; once installed, shows Launch.
function InstallerRow({ tool, onChanged, onError }: { tool: InstallableTool; onChanged: () => void; onError: (e: string) => void }) {
  const [busy, setBusy] = useState<'install' | null>(null)
  // When a Nexus auto-download isn't available, fall back to the mod page.
  const [needsNexus, setNeedsNexus] = useState(false)

  const install = useCallback(async () => {
    setBusy('install')
    setNeedsNexus(false)
    onError('')
    try {
      await backend.installTool(tool.kind)
      await onChanged()
    } catch (e) {
      const msg = String(e)
      if (msg.includes('nexus-fallback')) {
        setNeedsNexus(true)
        onError(`${tool.name}: ${msg.replace(/.*nexus-fallback:\s*/, '')}`)
      } else {
        onError(msg)
      }
    } finally {
      setBusy(null)
    }
  }, [tool.kind, tool.name, onChanged, onError])

  return (
    <div className="flex items-center gap-2 px-2.5 py-2 rounded border border-border bg-surface-2">
      <div className="flex-1 min-w-0">
        <div className="flex items-center gap-2">
          <span className="text-sm text-text-primary truncate">{tool.name}</span>
          {tool.useVfs && <Badge tone="accent">VFS</Badge>}
          <span className="text-[10px] text-text-muted uppercase tracking-wide">{tool.source}</span>
          {tool.installed && <span className="text-[11px] text-success">· installed</span>}
        </div>
        {tool.installed && tool.exe && (
          <div className="text-[11px] text-text-muted font-mono truncate" title={tool.exe}>{tool.exe}</div>
        )}
      </div>

      {tool.installed && tool.toolId ? (
        <>
          <LaunchButton toolId={tool.toolId} onError={onError} />
          <button
            onClick={install}
            disabled={busy === 'install'}
            title="Re-download and reinstall the latest version"
            className="shrink-0 px-2 py-1 text-xs border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors disabled:opacity-50 flex items-center gap-1.5"
          >
            {busy === 'install' && <Spinner />}
            Update
          </button>
        </>
      ) : needsNexus && tool.nexusPage ? (
        <button
          onClick={() => backend.openToolNexusPage(tool.kind)}
          className="shrink-0 px-3 py-1 text-xs font-medium border border-accent/50 text-accent rounded hover:bg-surface-3 transition-colors"
        >
          Open on Nexus ↗
        </button>
      ) : (
        <button
          onClick={install}
          disabled={busy === 'install'}
          className="shrink-0 px-3 py-1 text-xs font-semibold rounded bg-accent text-white hover:bg-accent-bright transition-colors disabled:opacity-50 flex items-center gap-1.5"
        >
          {busy === 'install' && <Spinner />}
          {busy === 'install' ? 'Installing…' : 'Download & Install'}
        </button>
      )}
    </div>
  )
}

// Mo2InstanceCard generates an MO2-compatible instance pointing at this pack's
// mods + priority, so tools with mod-manager conflict resolution (PGPatcher,
// DynDOLOD) read your real load order instead of guessing. The user pastes the
// path into the tool's "MO2 instance location" field.
function Mo2InstanceCard({ onError }: { onError: (e: string) => void }) {
  const [path, setPath] = useState('')
  const [busy, setBusy] = useState(false)
  const [copied, setCopied] = useState(false)

  const generate = useCallback(async () => {
    setBusy(true)
    onError('')
    try {
      setPath(await backend.generateMO2Instance())
    } catch (e) {
      onError(String(e))
    } finally {
      setBusy(false)
    }
  }, [onError])

  const copy = useCallback(async () => {
    try {
      await navigator.clipboard.writeText(path)
      setCopied(true)
      setTimeout(() => setCopied(false), 1500)
    } catch { /* clipboard may be unavailable; the path is shown to copy by hand */ }
  }, [path])

  return (
    <div className="border-t border-border pt-3 space-y-2">
      <div className="flex items-center justify-between gap-2">
        <span className="text-xs font-medium text-text-secondary">MO2 instance (for conflict resolution)</span>
        <button
          onClick={generate}
          disabled={busy}
          className="px-2.5 py-1 text-xs border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors disabled:opacity-50 flex items-center gap-1.5"
        >
          {busy && <Spinner />}
          {path ? 'Regenerate' : 'Generate'}
        </button>
      </div>
      <p className="text-[11px] text-text-muted">
        Tools like <span className="font-mono">PGPatcher</span> resolve mesh/texture conflicts by reading your
        mod priority from a mod manager. Generate an MO2-compatible view of this pack, then point the tool's
        “Mod Organizer 2 → Instance Location” at the path below. It's auto-refreshed each time you launch
        PGPatcher/DynDOLOD from here. No files are copied.
      </p>
      {path && (
        <div className="flex items-center gap-2">
          <code className="flex-1 min-w-0 truncate text-[11px] font-mono bg-surface-1 border border-border rounded px-2 py-1 text-text-secondary" title={path}>
            {path}
          </code>
          <button
            onClick={copy}
            className="shrink-0 px-2.5 py-1 text-xs border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors"
          >
            {copied ? 'Copied' : 'Copy'}
          </button>
        </div>
      )}
    </div>
  )
}

function LaunchButton({ toolId, disabled, onError }: { toolId: string; disabled?: boolean; onError: (e: string) => void }) {
  const [busy, setBusy] = useState(false)
  const launch = useCallback(async () => {
    setBusy(true)
    onError('')
    try {
      await backend.launchTool(toolId)
    } catch (e) {
      onError(String(e))
    } finally {
      setBusy(false)
    }
  }, [toolId, onError])
  return (
    <button
      onClick={launch}
      disabled={disabled || busy}
      title={disabled ? 'Executable not found' : 'Launch this tool'}
      className="shrink-0 px-3 py-1 text-xs font-semibold rounded bg-accent text-white hover:bg-accent-bright transition-colors disabled:opacity-40 disabled:cursor-not-allowed flex items-center gap-1.5"
    >
      {busy && <Spinner />}
      Launch
    </button>
  )
}

function Field({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <label className="block space-y-1">
      <span className="text-[11px] text-text-muted">{label}</span>
      {children}
    </label>
  )
}

function Badge({ tone, children }: { tone: 'accent' | 'danger'; children: React.ReactNode }) {
  const cls = tone === 'accent' ? 'text-accent border-accent/40' : 'text-danger border-danger/40'
  return <span className={`text-[10px] px-1.5 py-px rounded border ${cls} shrink-0`}>{children}</span>
}

function Spinner() {
  return (
    <svg className="animate-spin" width="11" height="11" viewBox="0 0 12 12" fill="none">
      <circle cx="6" cy="6" r="4.5" stroke="currentColor" strokeWidth="1.5" strokeDasharray="14 7" />
    </svg>
  )
}
