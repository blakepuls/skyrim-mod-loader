import { useEffect, useState } from 'react'
import * as backend from '../lib/backend'
import type { StagedMod } from '../types'

type RowStatus = 'pending' | 'installing' | 'done' | 'error'
interface Row extends StagedMod {
  selected: boolean
  status: RowStatus
  result?: string
}

// The last folder scanned, so it's there next time.
const DIR_KEY = 'sml.batch.dir'

/**
 * BatchInstaller — a temporary dev tool. Point it at a folder of downloaded mod
 * archives (e.g. the Nexus downloads dir), scan to classify each as simple/FOMOD
 * and detect ones already installed, then install the selected ones in one pass.
 * FOMOD installers are applied with an auto-computed "recommended defaults"
 * selection; multi-step FOMODs are flagged so you can review or deselect them and
 * run the real wizard instead.
 */
export function BatchInstaller({ onInstalled }: { onInstalled: () => void }) {
  const [dir, setDir] = useState(() => localStorage.getItem(DIR_KEY) ?? '')
  const [rows, setRows] = useState<Row[]>([])
  const [scanning, setScanning] = useState(false)
  const [installing, setInstalling] = useState(false)
  const [error, setError] = useState<string | null>(null)

  // Until a folder has been scanned, suggest the instance's own downloads folder.
  useEffect(() => {
    if (localStorage.getItem(DIR_KEY)) return
    backend.getInstancePath()
      .then(path => { if (path) setDir(current => current || `${path}\\downloads`) })
      .catch(() => {})
  }, [])

  async function scan() {
    setScanning(true)
    setError(null)
    try {
      const items = await backend.scanStagedDir(dir)
      localStorage.setItem(DIR_KEY, dir)
      setRows(
        items.map<Row>(it => ({
          ...it,
          selected: !it.installed && !it.err,
          status: it.installed ? 'done' : 'pending',
          result: it.installed ? 'already installed' : it.err || undefined,
        })),
      )
    } catch (e) {
      setError(String(e))
      setRows([])
    } finally {
      setScanning(false)
    }
  }

  function toggle(path: string) {
    setRows(rs => rs.map(r => (r.path === path ? { ...r, selected: !r.selected } : r)))
  }

  async function installSelected() {
    setInstalling(true)
    setError(null)
    const targets = rows.filter(r => r.selected && r.status !== 'done')
    for (const r of targets) {
      setRows(rs => rs.map(x => (x.path === r.path ? { ...x, status: 'installing' } : x)))
      try {
        const name =
          r.kind === 'fomod'
            ? await backend.installFomodArchive(r.path, r.defaultSel)
            : await backend.installSimpleArchive(r.path)
        setRows(rs => rs.map(x => (x.path === r.path ? { ...x, status: 'done', installed: true, result: name } : x)))
      } catch (e) {
        setRows(rs => rs.map(x => (x.path === r.path ? { ...x, status: 'error', result: String(e) } : x)))
      }
    }
    setInstalling(false)
    onInstalled()
  }

  const selectable = rows.filter(r => !r.installed && !r.err)
  const selectedCount = rows.filter(r => r.selected && r.status !== 'done').length
  const fomodMulti = rows.filter(r => r.selected && r.kind === 'fomod' && r.steps > 1).length

  return (
    <div className="flex flex-col h-full min-h-0 bg-surface-0/70">
      {/* Header / controls */}
      <div className="px-5 py-4 border-b border-border shrink-0">
        <div className="flex items-center gap-2 mb-1">
          <h2 className="text-sm font-semibold text-text-primary">Batch Installer</h2>
          <span className="text-[10px] uppercase tracking-wide px-1.5 py-0.5 rounded bg-amber-500/15 text-amber-400 light:text-amber-700 border border-amber-500/30">
            temporary
          </span>
        </div>
        <p className="text-xs text-text-muted mb-3">
          Installs every archive in a folder into the <strong>active pack</strong>. Simple mods install directly; FOMODs
          use recommended defaults. Switch to your Gameplay pack first. Nothing is enabled automatically — toggle mods on
          in the Mods tab after.
        </p>
        <div className="flex items-center gap-2">
          <input
            value={dir}
            onChange={e => setDir(e.target.value)}
            spellCheck={false}
            className="flex-1 px-2.5 py-1.5 rounded bg-surface-2 border border-border text-xs text-text-primary font-mono focus:outline-none focus:border-accent"
            placeholder="Folder of downloaded archives…"
          />
          <button
            onClick={scan}
            disabled={scanning || installing}
            className="px-3 py-1.5 rounded text-xs font-medium bg-surface-2 border border-border text-text-secondary hover:text-text-primary hover:bg-surface-3 disabled:opacity-50 transition-colors"
          >
            {scanning ? 'Scanning…' : 'Scan'}
          </button>
          <button
            onClick={installSelected}
            disabled={installing || scanning || selectedCount === 0}
            className="px-3 py-1.5 rounded text-xs font-semibold bg-accent text-surface-0 hover:brightness-110 disabled:opacity-40 transition-all"
          >
            {installing ? 'Installing…' : `Install ${selectedCount || ''}`.trim()}
          </button>
        </div>
        {error && <div className="mt-2 text-xs text-red-400 light:text-red-700">{error}</div>}
        {rows.length > 0 && (
          <div className="mt-2 flex gap-3 text-[11px] text-text-muted">
            <span>{rows.length} archives</span>
            <span>{selectable.length} installable</span>
            {fomodMulti > 0 && (
              <span className="text-amber-400 light:text-amber-700" title="Multi-step FOMODs use recommended defaults — review these">
                ⚠ {fomodMulti} multi-step FOMOD{fomodMulti === 1 ? '' : 's'}
              </span>
            )}
          </div>
        )}
      </div>

      {/* List */}
      <div className="flex-1 overflow-auto min-h-0 px-3 py-2">
        {rows.length === 0 ? (
          <div className="text-xs text-text-muted p-4">
            {scanning ? 'Scanning…' : 'Enter a folder and press Scan.'}
          </div>
        ) : (
          <ul className="flex flex-col gap-1">
            {rows.map(r => (
              <li
                key={r.path}
                className="flex items-center gap-2.5 px-2.5 py-1.5 rounded border border-border/60 bg-surface-1/60"
              >
                <input
                  type="checkbox"
                  checked={r.selected}
                  disabled={r.installed || !!r.err || installing || r.status === 'done'}
                  onChange={() => toggle(r.path)}
                  className="accent-accent"
                />
                <div className="flex-1 min-w-0">
                  <div className="text-xs text-text-primary truncate" title={r.file}>
                    {r.name || r.file}
                  </div>
                  <div className="text-[10px] text-text-muted truncate">{r.file}</div>
                </div>

                <KindBadge kind={r.kind} steps={r.steps} sel={r.defaultSel?.length ?? 0} />
                <StatusPill row={r} />
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  )
}

function KindBadge({ kind, steps, sel }: { kind: string; steps: number; sel: number }) {
  if (kind === 'fomod') {
    return (
      <span
        title={`FOMOD · ${steps} step${steps === 1 ? '' : 's'} · ${sel} option${sel === 1 ? '' : 's'} auto-selected`}
        className="text-[10px] px-1.5 py-0.5 rounded bg-violet-500/15 text-violet-300 light:text-violet-700 border border-violet-500/30 whitespace-nowrap"
      >
        FOMOD · {sel} opt
      </span>
    )
  }
  if (kind === '') {
    return <span className="text-[10px] px-1.5 py-0.5 rounded bg-red-500/15 text-red-400 light:text-red-700 border border-red-500/30">error</span>
  }
  return (
    <span className="text-[10px] px-1.5 py-0.5 rounded bg-sky-500/15 text-sky-300 light:text-sky-700 border border-sky-500/30">simple</span>
  )
}

function StatusPill({ row }: { row: Row }) {
  const map: Record<RowStatus, { label: string; cls: string }> = {
    pending: { label: '—', cls: 'text-text-muted' },
    installing: { label: 'installing…', cls: 'text-accent' },
    done: { label: row.result === 'already installed' ? 'already installed' : 'installed ✓', cls: 'text-emerald-400 light:text-emerald-700' },
    error: { label: 'failed', cls: 'text-red-400 light:text-red-700' },
  }
  const s = map[row.status]
  return (
    <span className={`text-[10px] w-[92px] text-right truncate ${s.cls}`} title={row.result || s.label}>
      {s.label}
    </span>
  )
}
