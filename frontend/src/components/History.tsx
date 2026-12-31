import { useCallback, useEffect, useRef, useState } from 'react'
import * as backend from '../lib/backend'
import type { BranchInfo, CommitInfo, DiffResult, PackVcsState } from '../types'

interface Props {
  // Called after a commit/checkout/branch op so the app refreshes mods + load order.
  onChanged: () => void
}

const emptyStatus: DiffResult = { components: [], pluginsChanged: false, backgroundChanged: false }
const emptyState: PackVcsState = { head: '', branch: '', detached: false, branches: [] }

export function History({ onChanged }: Props) {
  const [state, setState] = useState<PackVcsState>(emptyState)
  const [commits, setCommits] = useState<CommitInfo[]>([])
  const [status, setStatus] = useState<DiffResult>(emptyStatus)
  const [selected, setSelected] = useState<string | null>(null)
  const [diff, setDiff] = useState<DiffResult | null>(null)
  const [message, setMessage] = useState('')
  const [busy, setBusy] = useState(false)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [notice, setNotice] = useState<string | null>(null)
  // Inline new-branch popover. null = closed; fromHash set when branching from a past
  // commit. (We use an in-app popover because WebView2 has no window.prompt.)
  const [branching, setBranching] = useState<{ fromHash?: string } | null>(null)
  const [branchName, setBranchName] = useState('')
  // Inline merge popover: pick a target branch to fold the current branch into.
  const [merging, setMerging] = useState(false)
  const [mergeTarget, setMergeTarget] = useState('')
  // In-app confirmation, replacing window.confirm (WebView2's native dialog is ugly and
  // out of place). ask() returns a promise that resolves true/false on the user's click.
  const [confirmState, setConfirmState] = useState<{
    message: string
    confirmLabel?: string
    danger?: boolean
    resolve: (ok: boolean) => void
  } | null>(null)
  // Resizable CHANGES section height (HISTORY fills the rest), like VS Code's panels.
  // Persisted so it survives tab switches (the component unmounts when you leave).
  const [changesH, setChangesH] = useState(() => {
    const v = Number(localStorage.getItem('sml.history.changesH'))
    return v >= 96 && v <= 560 ? v : 220
  })
  // Upper bound for the CHANGES height, derived from the actual pane height so the
  // drag handle + HISTORY can never be pushed off-screen in a short window. The
  // pane = CHANGES + handle + HISTORY; reserve the handle and a HISTORY floor.
  const paneRef = useRef<HTMLDivElement>(null)
  const [maxChangesH, setMaxChangesH] = useState(560)

  useEffect(() => {
    localStorage.setItem('sml.history.changesH', String(changesH))
  }, [changesH])

  useEffect(() => {
    const el = paneRef.current
    if (!el) return
    const HANDLE = 6
    const HISTORY_MIN = 120
    const recompute = () => {
      const max = Math.max(96, el.clientHeight - HANDLE - HISTORY_MIN)
      setMaxChangesH(max)
      setChangesH(h => Math.min(h, max))
    }
    recompute()
    const ro = new ResizeObserver(recompute)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  const load = useCallback(async () => {
    try {
      const [st, log, status] = await Promise.all([
        backend.getPackVcsState(),
        backend.getPackHistory(),
        backend.getPackStatus(),
      ])
      setState(st)
      setCommits(log)
      setStatus(status)
    } catch (e) {
      setError(String(e))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    load()
  }, [load])

  useEffect(() => {
    if (!selected) {
      setDiff(null)
      return
    }
    let live = true
    backend.diffCommit(selected).then(
      d => live && setDiff(d),
      () => live && setDiff(null),
    )
    return () => {
      live = false
    }
  }, [selected])

  const ask = useCallback(
    (message: string, opts?: { confirmLabel?: string; danger?: boolean }) =>
      new Promise<boolean>(resolve => {
        setConfirmState({ message, confirmLabel: opts?.confirmLabel, danger: opts?.danger, resolve })
      }),
    [],
  )

  function resolveConfirm(ok: boolean) {
    setConfirmState(s => {
      s?.resolve(ok)
      return null
    })
  }

  const changeCount =
    status.components.length + (status.pluginsChanged ? 1 : 0) + (status.backgroundChanged ? 1 : 0)
  const dirty = changeCount > 0

  async function run(fn: () => Promise<void>, ok?: string) {
    setBusy(true)
    setError(null)
    setNotice(null)
    try {
      await fn()
      if (ok) setNotice(ok)
      await load()
      onChanged()
    } catch (e) {
      setError(String(e))
    } finally {
      setBusy(false)
    }
  }

  async function handleCommit() {
    if (!message.trim()) {
      setError('Enter a commit message.')
      return
    }
    await run(async () => {
      const res = await backend.commitPack(message.trim())
      if (res.committed) {
        setMessage('')
      } else {
        throw new Error('No changes to commit.')
      }
    }, 'Committed.')
  }

  async function handleCheckout(ref: string, label: string) {
    setError(null)
    let confirmMsg = `Check out ${label}? Uncommitted changes will be lost.`
    try {
      const shared = await backend.sharedRevertWarning(ref)
      if (shared.length > 0) {
        confirmMsg =
          `Checking out ${label} changes mods also used by other packs:\n  ${shared.join(', ')}\n\n` +
          `Their files change for those packs too. Continue?`
      }
    } catch {
      /* fall back to generic confirm */
    }
    if (!(await ask(confirmMsg, { confirmLabel: 'Check out', danger: true }))) return
    await run(() => backend.checkout(ref), `Checked out ${label}.`)
    setSelected(null)
  }

  function startBranch(fromHash?: string) {
    setError(null)
    setBranchName('')
    setBranching({ fromHash })
  }

  async function confirmBranch() {
    const name = branchName.trim()
    if (!name) return
    // Branch (and switch) at HEAD or at a past commit in one step — no detached HEAD.
    const fromHash = branching?.fromHash ?? ''
    await run(() => backend.createBranchFrom(name, fromHash), `Created branch "${name}".`)
    setBranching(null)
    setBranchName('')
    setSelected(null)
  }

  // Going back to an old checkpoint: append-only, stays on the current branch.
  async function handleRestore(hash: string) {
    setError(null)
    let warn = ''
    try {
      const shared = await backend.sharedRevertWarning(hash)
      if (shared.length > 0) {
        warn = `\n\nHeads up — this also changes mods shared with other packs:\n  ${shared.join(', ')}`
      }
    } catch {
      /* ignore; restore is still safe for this pack */
    }
    const ok = await ask(
      `Restore this checkpoint?\n\nYour pack goes back to the state at ${hash.slice(0, 7)}. ` +
        `It's saved as a new checkpoint on "${state.branch || 'main'}", so nothing is lost and you stay on your branch.${warn}`,
      { confirmLabel: 'Restore' },
    )
    if (!ok) return
    await run(() => backend.restoreCommit(hash), 'Restored.')
    setSelected(null)
  }

  async function handleDeleteBranch(name: string) {
    const ok = await ask(`Delete branch "${name}"? Its commits remain until garbage-collected.`, {
      confirmLabel: 'Delete branch',
      danger: true,
    })
    if (!ok) return
    await run(() => backend.deleteBranch(name), `Deleted branch "${name}".`)
  }

  function startMerge() {
    setError(null)
    const others = state.branches.map(b => b.name).filter(n => n !== state.branch)
    setMergeTarget(others.includes('main') ? 'main' : others[0] ?? '')
    setMerging(true)
  }

  async function confirmMerge() {
    const target = mergeTarget
    const source = state.branch
    if (!target || target === source) return
    const ok = await ask(
      `Merge "${source}" into "${target}"?\n\n"${target}" will be updated to match "${source}" — for a modpack, the source branch always wins (no line-by-line merge).`,
      { confirmLabel: 'Merge' },
    )
    if (!ok) return
    let summary = ''
    await run(async () => {
      const res = await backend.mergeBranch(target, source)
      summary = res.alreadyMerged
        ? `"${target}" already contained "${source}" — nothing to merge.`
        : res.fastForward
          ? `Fast-forwarded "${target}" to "${source}".`
          : `Merged "${source}" into "${target}".`
    })
    if (summary) setNotice(summary)
    setMerging(false)
    setSelected(null)
  }

  function startResize(e: React.MouseEvent) {
    e.preventDefault()
    const startY = e.clientY
    const startH = changesH
    function move(ev: MouseEvent) {
      setChangesH(Math.max(96, Math.min(maxChangesH, startH + (ev.clientY - startY))))
    }
    function up() {
      window.removeEventListener('mousemove', move)
      window.removeEventListener('mouseup', up)
    }
    window.addEventListener('mousemove', move)
    window.addEventListener('mouseup', up)
  }

  return (
    <div className="flex h-full">
      {/* Left column: branch · commit · changes · history */}
      <div className="relative w-[440px] border-r border-border flex flex-col shrink-0 min-h-0">
        {/* Branch bar */}
        <div className="flex items-center gap-2 px-3 py-2 border-b border-border shrink-0">
          <BranchIcon />
          {state.detached ? (
            <span className="text-sm font-medium text-amber-400 light:text-amber-700 px-1">Viewing old checkpoint</span>
          ) : state.branches.length > 1 ? (
            <BranchSwitcher
              branches={state.branches}
              current={state.branch}
              disabled={busy}
              onSelect={name => handleCheckout(name, `branch "${name}"`)}
            />
          ) : (
            <span className="text-sm font-medium text-text-primary px-1">{state.branch || 'main'}</span>
          )}

          <div className="flex-1" />

          <button
            onClick={() => startBranch()}
            disabled={busy || !state.head}
            title={state.head ? 'Create a new branch at HEAD' : 'Commit once before you can branch'}
            className="text-xs text-text-secondary hover:text-text-primary border border-border hover:border-text-secondary rounded px-2 py-1 transition-colors disabled:opacity-50"
          >
            + Branch
          </button>
          {!state.detached && state.branches.length > 1 && (
            <>
              <button
                onClick={startMerge}
                disabled={busy}
                title="Fold this branch into another (source wins)"
                className="text-xs text-text-secondary hover:text-text-primary border border-border hover:border-text-secondary rounded px-2 py-1 transition-colors disabled:opacity-50"
              >
                Merge…
              </button>
              <button
                onClick={() => handleDeleteBranch(state.branch)}
                disabled={busy}
                title="Delete the current branch"
                className="text-xs text-text-muted hover:text-red-400 light:hover:text-red-700 transition-colors disabled:opacity-50"
              >
                Delete
              </button>
            </>
          )}
        </div>

        {state.detached ? (
          <div className="px-3 py-2 text-xs text-amber-400 light:text-amber-700 bg-amber-500/10 border-b border-amber-500/20">
            You're viewing an older checkpoint. Use “Branch here” to keep changes on a new branch, or switch back to a branch above.
          </div>
        ) : (
          !state.head && (
            <div className="px-3 py-1.5 text-xs text-text-muted border-b border-border/60">
              On <span className="text-text-secondary">{state.branch || 'main'}</span> — make your first commit to start its history.
            </div>
          )
        )}

        {/* Commit message + button */}
        <div className="p-3 border-b border-border shrink-0 space-y-2">
          <input
            value={message}
            onChange={e => setMessage(e.target.value)}
            onKeyDown={e => {
              if (e.key === 'Enter' && !busy && dirty) handleCommit()
            }}
            placeholder="Message (Enter to commit)"
            disabled={busy || state.detached}
            className="w-full bg-surface-0 border border-border rounded px-2 py-1.5 text-sm text-text-primary placeholder:text-text-muted focus:outline-none focus:border-accent disabled:opacity-50"
          />
          <button
            onClick={handleCommit}
            disabled={busy || !dirty || state.detached}
            className="w-full bg-accent/90 hover:bg-accent text-surface-0 text-sm font-medium rounded px-3 py-1.5 transition-colors disabled:opacity-40"
          >
            Commit{dirty ? ` ${changeCount}` : ''}
          </button>
          {notice && <div className="text-xs text-text-muted">{notice}</div>}
          {error && <div className="text-xs text-red-400 light:text-red-700 whitespace-pre-wrap">{error}</div>}
        </div>

        {/* Resizable pane: CHANGES (fixed, draggable) + HISTORY (fills rest). The ref
            measures available height so changesH can be capped (see effect above). */}
        <div ref={paneRef} className="flex-1 flex flex-col min-h-0">
        {/* CHANGES (uncommitted) — resizable */}
        <div className="flex flex-col border-b border-border shrink-0 min-h-0" style={{ height: Math.min(changesH, maxChangesH) }}>
          <SectionHeader label="Changes" count={changeCount} />
          <div className="flex-1 overflow-y-auto px-2 pt-2 pb-2">
            {loading ? (
              <div className="px-1 py-2 text-sm text-text-muted">Checking for changes…</div>
            ) : !dirty ? (
              <div className="px-1 py-2 text-sm text-text-muted">No changes — working tree matches HEAD.</div>
            ) : (
              <div className="space-y-1">
                {status.components.map(c => (
                  <ChangeRow key={`${c.kind}/${c.id}`} change={c.change} id={c.id} root={c.kind === 'root'} />
                ))}
                {status.pluginsChanged && <ChangeRow change="moved" id="Plugin load order" />}
                {status.backgroundChanged && <ChangeRow change="content" id="Pack background" />}
              </div>
            )}
          </div>
        </div>

        {/* Drag handle */}
        <div
          onMouseDown={startResize}
          title="Drag to resize"
          className="h-1.5 shrink-0 cursor-row-resize bg-border/60 hover:bg-accent transition-colors"
        />

        {/* HISTORY (commits) — fills the rest, with a floor so it stays visible */}
        <div className="flex-1 flex flex-col min-h-0" style={{ minHeight: 120 }}>
          <SectionHeader label={`History · ${state.branch || 'main'}`} count={commits.length} />
          <div className="flex-1 overflow-y-auto">
            {commits.length === 0 ? (
              <div className="p-4 text-sm text-text-muted">
                No commits yet. Commit to snapshot the pack's current mods and load order.
              </div>
            ) : (
              commits.map(c => (
                <button
                  key={c.hash}
                  onClick={() => setSelected(c.hash === selected ? null : c.hash)}
                  className={`w-full text-left px-3 py-2 border-b border-border/60 transition-colors ${
                    selected === c.hash ? 'bg-surface-2' : 'hover:bg-surface-1'
                  }`}
                >
                  <div className="flex items-center gap-2">
                    <span className="text-sm text-text-primary truncate">{c.message || '(no message)'}</span>
                    {c.hash === state.head && (
                      <span className="text-[10px] uppercase tracking-wider text-accent border border-accent/50 rounded px-1 shrink-0">
                        HEAD
                      </span>
                    )}
                  </div>
                  <div className="text-xs text-text-muted mt-0.5">
                    {c.hash.slice(0, 7)} · {formatTime(c.time)}
                  </div>
                </button>
              ))
            )}
          </div>
        </div>
        </div>

        {/* New-branch popover: floats above the tree, dismissed by clicking off. */}
        {branching !== null && (
          <>
            <div className="fixed inset-0 z-40" onClick={() => setBranching(null)} />
            <div className="absolute z-50 top-11 right-3 w-64 bg-surface-1 border border-border rounded-md shadow-xl p-3 space-y-2">
              <div className="text-xs font-medium text-text-secondary uppercase tracking-wider">
                New branch {branching.fromHash ? 'from commit' : `from ${state.branch || 'main'}`}
              </div>
              <input
                autoFocus
                value={branchName}
                onChange={e => setBranchName(e.target.value)}
                onKeyDown={e => {
                  if (e.key === 'Enter' && !busy) confirmBranch()
                  if (e.key === 'Escape') setBranching(null)
                }}
                placeholder="branch-name"
                disabled={busy}
                className="w-full bg-surface-0 border border-border rounded px-2 py-1.5 text-sm text-text-primary placeholder:text-text-muted focus:outline-none focus:border-accent disabled:opacity-50"
              />
              <div className="flex gap-2">
                <button
                  onClick={confirmBranch}
                  disabled={busy || !branchName.trim()}
                  className="flex-1 bg-accent/90 hover:bg-accent text-surface-0 text-sm font-medium rounded px-3 py-1.5 transition-colors disabled:opacity-40"
                >
                  Create
                </button>
                <button
                  onClick={() => setBranching(null)}
                  disabled={busy}
                  className="text-sm text-text-secondary hover:text-text-primary border border-border rounded px-3 py-1.5 transition-colors"
                >
                  Cancel
                </button>
              </div>
            </div>
          </>
        )}

        {/* Merge popover: choose which branch to fold the current branch into. */}
        {merging && (
          <>
            <div className="fixed inset-0 z-40" onClick={() => setMerging(false)} />
            <div className="absolute z-50 top-11 right-3 w-72 bg-surface-1 border border-border rounded-md shadow-xl p-3 space-y-2">
              <div className="text-xs font-medium text-text-secondary uppercase tracking-wider">
                Merge “{state.branch}” into
              </div>
              <select
                value={mergeTarget}
                onChange={e => setMergeTarget(e.target.value)}
                disabled={busy}
                className="w-full bg-surface-0 border border-border rounded px-2 py-1.5 text-sm text-text-primary focus:outline-none focus:border-accent disabled:opacity-50"
              >
                {state.branches
                  .filter(b => b.name !== state.branch)
                  .map(b => (
                    <option key={b.name} value={b.name}>
                      {b.name}
                    </option>
                  ))}
              </select>
              <div className="text-xs text-text-muted">
                Source wins — the target is updated to match this branch.
              </div>
              <div className="flex gap-2">
                <button
                  onClick={confirmMerge}
                  disabled={busy || !mergeTarget}
                  className="flex-1 bg-accent/90 hover:bg-accent text-surface-0 text-sm font-medium rounded px-3 py-1.5 transition-colors disabled:opacity-40"
                >
                  Merge
                </button>
                <button
                  onClick={() => setMerging(false)}
                  disabled={busy}
                  className="text-sm text-text-secondary hover:text-text-primary border border-border rounded px-3 py-1.5 transition-colors"
                >
                  Cancel
                </button>
              </div>
            </div>
          </>
        )}
      </div>

      {/* Right: selected commit detail */}
      <div className="flex-1 flex flex-col min-w-0">
        {selected ? (
          <CommitDetail
            commit={commits.find(c => c.hash === selected) ?? null}
            isHead={selected === state.head}
            diff={diff}
            busy={busy}
            onRestore={() => handleRestore(selected)}
            onBranchHere={() => startBranch(selected)}
          />
        ) : (
          <div className="flex-1 flex items-center justify-center text-sm text-text-muted">
            Select a commit to see what it changed.
          </div>
        )}
      </div>

      {confirmState && (
        <ConfirmDialog
          message={confirmState.message}
          confirmLabel={confirmState.confirmLabel}
          danger={confirmState.danger}
          onConfirm={() => resolveConfirm(true)}
          onCancel={() => resolveConfirm(false)}
        />
      )}
    </div>
  )
}

function ConfirmDialog({
  message,
  confirmLabel,
  danger,
  onConfirm,
  onCancel,
}: {
  message: string
  confirmLabel?: string
  danger?: boolean
  onConfirm: () => void
  onCancel: () => void
}) {
  return (
    <div
      className="fixed inset-0 bg-black/60 flex items-center justify-center z-[60]"
      onClick={onCancel}
    >
      <div
        className="bg-surface-1 border border-border rounded-lg w-[400px] shadow-2xl p-5 space-y-4"
        onClick={e => e.stopPropagation()}
        onKeyDown={e => {
          if (e.key === 'Escape') onCancel()
          if (e.key === 'Enter') onConfirm()
        }}
      >
        <div className="text-sm text-text-primary whitespace-pre-wrap">{message}</div>
        <div className="flex items-center justify-end gap-2">
          <button
            onClick={onCancel}
            className="text-sm text-text-secondary hover:text-text-primary border border-border rounded px-3 py-1.5 transition-colors"
          >
            Cancel
          </button>
          <button
            autoFocus
            onClick={onConfirm}
            className={`text-sm font-medium rounded px-3 py-1.5 transition-colors text-surface-0 ${
              danger ? 'bg-red-500/90 hover:bg-red-500' : 'bg-accent/90 hover:bg-accent'
            }`}
          >
            {confirmLabel ?? 'Confirm'}
          </button>
        </div>
      </div>
    </div>
  )
}

function SectionHeader({ label, count }: { label: string; count: number }) {
  return (
    <div className="flex items-center gap-2 px-3 py-1.5 shrink-0 bg-surface-1/95 border-b border-border/60">
      <span className="text-xs font-medium text-text-secondary uppercase tracking-wider">{label}</span>
      {count > 0 && (
        <span className="text-[10px] font-semibold text-text-secondary bg-surface-2 rounded-full px-1.5 min-w-[18px] text-center">
          {count}
        </span>
      )}
    </div>
  )
}

function ChangeRow({ change, id, root }: { change: string; id: string; root?: boolean }) {
  return (
    <div className="flex items-center gap-2 text-sm px-1">
      <ChangeBadge change={change} />
      <span className="text-text-primary truncate">{id}</span>
      {root && <span className="text-xs text-text-muted shrink-0">(game root)</span>}
    </div>
  )
}

function CommitDetail({
  commit,
  isHead,
  diff,
  busy,
  onRestore,
  onBranchHere,
}: {
  commit: CommitInfo | null
  isHead: boolean
  diff: DiffResult | null
  busy: boolean
  onRestore: () => void
  onBranchHere: () => void
}) {
  if (!commit) return null
  return (
    <div className="flex flex-col h-full">
      <div className="flex items-center justify-between px-4 py-3 border-b border-border shrink-0 gap-3">
        <div className="min-w-0">
          <div className="text-sm font-medium text-text-primary truncate">{commit.message || '(no message)'}</div>
          <div className="text-xs text-text-muted mt-0.5">
            {commit.hash.slice(0, 7)} · {formatTime(commit.time)}
          </div>
        </div>
        <div className="flex items-center gap-2 shrink-0">
          <button
            onClick={onBranchHere}
            disabled={busy}
            title="Create a new branch starting at this commit"
            className="text-sm text-text-secondary hover:text-text-primary border border-border hover:border-text-secondary rounded px-3 py-1 transition-colors disabled:opacity-40"
          >
            Branch here
          </button>
          <button
            onClick={onRestore}
            disabled={busy || isHead}
            title={isHead ? 'This is the current checkpoint' : 'Go back to this checkpoint (saved as a new one)'}
            className="text-sm text-text-secondary hover:text-text-primary border border-border hover:border-text-secondary rounded px-3 py-1 transition-colors disabled:opacity-40"
          >
            {isHead ? 'Current' : 'Restore'}
          </button>
        </div>
      </div>

      <div className="flex-1 overflow-y-auto p-4 space-y-3">
        <div className="text-xs font-medium text-text-secondary uppercase tracking-wider">Changes in this commit</div>
        {!diff ? (
          <div className="text-sm text-text-muted">Loading…</div>
        ) : diff.components.length === 0 && !diff.pluginsChanged && !diff.backgroundChanged ? (
          <div className="text-sm text-text-muted">No tracked changes (first commit or metadata only).</div>
        ) : (
          <div className="space-y-1.5">
            {diff.components.map(c => (
              <ChangeRow key={`${c.kind}/${c.id}`} change={c.change} id={c.id} root={c.kind === 'root'} />
            ))}
            {diff.pluginsChanged && <ChangeRow change="moved" id="Plugin load order" />}
            {diff.backgroundChanged && <ChangeRow change="content" id="Pack background" />}
          </div>
        )}
      </div>
    </div>
  )
}

function ChangeBadge({ change }: { change: string }) {
  const map: Record<string, { label: string; cls: string }> = {
    added: { label: 'A', cls: 'text-emerald-400 light:text-emerald-700 border-emerald-500/40' },
    removed: { label: 'D', cls: 'text-red-400 light:text-red-700 border-red-500/40' },
    content: { label: 'M', cls: 'text-amber-400 light:text-amber-700 border-amber-500/40' },
    enabled: { label: 'on', cls: 'text-emerald-400 light:text-emerald-700 border-emerald-500/40' },
    disabled: { label: 'off', cls: 'text-text-muted border-border' },
    moved: { label: '↕', cls: 'text-sky-400 light:text-sky-700 border-sky-500/40' },
  }
  const m = map[change] ?? { label: change, cls: 'text-text-muted border-border' }
  return (
    <span
      title={change}
      className={`text-[10px] font-semibold uppercase tracking-wider border rounded px-1 shrink-0 min-w-[20px] text-center ${m.cls}`}
    >
      {m.label}
    </span>
  )
}

// BranchSwitcher is a styled dropdown (the native <select> looked out of place). Shows
// the current branch and a menu to switch; dismisses on outside click.
function BranchSwitcher({
  branches,
  current,
  disabled,
  onSelect,
}: {
  branches: BranchInfo[]
  current: string
  disabled: boolean
  onSelect: (name: string) => void
}) {
  const [open, setOpen] = useState(false)
  return (
    <div className="relative">
      <button
        onClick={() => setOpen(o => !o)}
        disabled={disabled}
        className="flex items-center gap-1.5 bg-surface-0 border border-border hover:border-text-secondary rounded px-2 py-1 text-sm text-text-primary focus:outline-none focus:border-accent disabled:opacity-60 min-w-[140px] transition-colors"
      >
        <span className="truncate flex-1 text-left">{current || 'main'}</span>
        <Caret open={open} />
      </button>
      {open && (
        <>
          <div className="fixed inset-0 z-40" onClick={() => setOpen(false)} />
          <div className="absolute z-50 mt-1 left-0 min-w-[180px] max-h-64 overflow-y-auto bg-surface-1 border border-border rounded-md shadow-xl py-1">
            {branches.map(b => (
              <button
                key={b.name}
                onClick={() => {
                  setOpen(false)
                  if (b.name !== current) onSelect(b.name)
                }}
                className={`w-full flex items-center gap-2 text-left px-2.5 py-1.5 text-sm hover:bg-surface-2 transition-colors ${
                  b.name === current ? 'text-accent' : 'text-text-primary'
                }`}
              >
                <span className="w-3 shrink-0 text-center">{b.name === current ? '✓' : ''}</span>
                <span className="truncate">{b.name}</span>
              </button>
            ))}
          </div>
        </>
      )}
    </div>
  )
}

function Caret({ open }: { open: boolean }) {
  return (
    <svg
      width="12"
      height="12"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      className={`text-text-muted shrink-0 transition-transform ${open ? 'rotate-180' : ''}`}
    >
      <path d="M6 9l6 6 6-6" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  )
}

function BranchIcon() {
  return (
    <svg
      width="14"
      height="14"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      className="text-text-muted shrink-0"
    >
      <circle cx="6" cy="6" r="2.5" />
      <circle cx="6" cy="18" r="2.5" />
      <circle cx="18" cy="8" r="2.5" />
      <path d="M6 8.5v7" strokeLinecap="round" />
      <path d="M18 10.5c0 3-3 4-6 4.5" strokeLinecap="round" />
    </svg>
  )
}

function formatTime(rfc3339: string): string {
  const d = new Date(rfc3339)
  if (isNaN(d.getTime())) return rfc3339
  return d.toLocaleString()
}
