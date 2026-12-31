import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { DepExpr, FomodConfig, FomodGroup, FomodPlugin, FomodStep } from '../types'
import * as backend from '../lib/backend'

interface Props {
  config: FomodConfig
  archivePath: string
  installing: boolean
  error: string | null
  /** Pre-seed the wizard with an existing selection (used by Reconfigure). */
  initialSelectedIds?: string[]
  /** Label for the confirm button (default "Install"). */
  confirmLabel?: string
  onCancel: () => void
  onInstall: (selectedIds: string[]) => void
}

function isRadio(g: FomodGroup) {
  return g.type === 'SelectExactlyOne' || g.type === 'SelectAtMostOne'
}

// ── FOMOD condition-flag evaluation ──────────────────────────────────────────
// A plugin's type (Required / Optional / NotUsable / …) and a step's visibility
// can depend on condition flags set by options chosen on earlier steps. We track
// those flags from the current selection and evaluate them live, mirroring how
// the installer engine resolves conditionalFileInstalls at install time.

function depSatisfied(dep: DepExpr | undefined, flags: Map<string, string>): boolean {
  // `flags` may be null when the dependency only had unmodeled kinds (file/game
  // deps): Go marshals an empty slice as `null`. No modeled rules ⇒ satisfied.
  if (!dep || !dep.flags || dep.flags.length === 0) return true
  if (dep.operator?.toLowerCase() === 'or') {
    return dep.flags.some(f => flags.get(f.name) === f.value)
  }
  return dep.flags.every(f => flags.get(f.name) === f.value)
}

// The effective type of an option given the current flag state: the first
// matching dependency pattern wins, else the dependency default, else the static
// type.
function effType(p: FomodPlugin, flags: Map<string, string>): string {
  if (p.typePatterns && p.typePatterns.length > 0) {
    for (const pat of p.typePatterns) {
      if (depSatisfied(pat.deps, flags)) return pat.type
    }
    return p.defaultType || p.typeName || 'Optional'
  }
  return p.typeName
}

// Walk the steps top-to-bottom, accumulating flags from selected options in
// visible steps (later sets override earlier — matching the engine). Returns the
// resulting flag state plus which steps are visible.
function computeState(steps: FomodStep[], selected: Set<string>) {
  const flags = new Map<string, string>()
  const visible: boolean[] = []
  for (const step of steps) {
    const vis = depSatisfied(step.visible, flags)
    visible.push(vis)
    if (!vis) continue
    for (const g of step.groups) {
      for (const p of g.plugins) {
        if (selected.has(p.id)) {
          for (const f of p.setFlags ?? []) flags.set(f.name, f.value)
        }
      }
    }
  }
  return { flags, visible }
}

// Default selection across every group, honoring static plugin types (flags
// aren't known yet at init; the reconcile effect fixes up conditional types).
function initialSelection(config: FomodConfig): Set<string> {
  const sel = new Set<string>()
  for (const step of config.steps) {
    for (const g of step.groups) {
      const usable = g.plugins.filter(p => p.typeName !== 'NotUsable')
      if (g.type === 'SelectAll') {
        usable.forEach(p => sel.add(p.id))
        continue
      }
      g.plugins.forEach(p => {
        if (p.typeName === 'Required' || p.typeName === 'Recommended') sel.add(p.id)
      })
      // A radio group must have exactly one; default to first usable if none yet.
      if (isRadio(g) && !usable.some(p => sel.has(p.id)) && g.type === 'SelectExactlyOne' && usable[0]) {
        sel.add(usable[0].id)
      }
    }
  }
  return sel
}

// Seed the wizard from a previously-recorded selection (Reconfigure), keeping
// only ids that still exist. Constraint fix-up is left to the reconcile effect.
function seedSelection(config: FomodConfig, seedIds?: string[]): Set<string> {
  if (!seedIds || seedIds.length === 0) return initialSelection(config)
  const allIds = new Set(config.steps.flatMap(s => s.groups.flatMap(g => g.plugins.map(p => p.id))))
  const seed = seedIds.filter(id => allIds.has(id))
  if (seed.length === 0) return initialSelection(config)
  return new Set(seed)
}

// Fetch FOMOD preview images (base64 data URIs) in one batched pass, cached for
// the wizard's lifetime. Each extraction spawns a 7z process and, for a solid
// .7z, decompresses the block up to the entry — so the old one-request-per-image
// fan-out could launch dozens of full-archive decompressions at once and hang
// the machine. getFomodImages extracts the whole set in a single pass (one 7z,
// one decompress), which is what keeps previews fast on multi-GB mods.
function useFomodImages(archivePath: string) {
  const [images, setImages] = useState<Record<string, string>>({})
  const requested = useRef<Set<string>>(new Set()) // ever requested — dedupes across the lifetime

  const loadMany = useCallback((entries: string[]) => {
    const fresh = entries.filter(e => e && !requested.current.has(e))
    if (fresh.length === 0) return
    fresh.forEach(e => requested.current.add(e))
    // Mark everything requested (missing ones as '') so the UI resolves to a
    // "no preview" state instead of spinning forever on an entry 7z never returns.
    const settle = (map: Record<string, string>) =>
      setImages(prev => {
        const next = { ...prev }
        for (const e of fresh) next[e] = map[e] ?? ''
        return next
      })
    backend.getFomodImages(archivePath, fresh).then(settle).catch(() => settle({}))
  }, [archivePath])

  return { images, loadMany }
}

export function FomodWizard({ config, archivePath, installing, error, initialSelectedIds, confirmLabel, onCancel, onInstall }: Props) {
  const steps = config.steps.length > 0 ? config.steps : [{ name: 'Options', groups: [] }]
  const [stepIdx, setStepIdx] = useState(0)
  const [selected, setSelected] = useState<Set<string>>(() => seedSelection(config, initialSelectedIds))
  const [pinnedId, setPinnedId] = useState<string | null>(null) // last option clicked this step
  const [hoverId, setHoverId] = useState<string | null>(null)
  const { images, loadMany } = useFomodImages(archivePath)

  // Live flag state + step visibility, recomputed whenever the selection changes.
  const { flags, visible } = useMemo(() => computeState(steps, selected), [steps, selected])
  const typeOf = useCallback((p: FomodPlugin) => effType(p, flags), [flags])
  const forcedOn = (p: FomodPlugin) => typeOf(p) === 'Required'
  const forcedOff = (p: FomodPlugin) => typeOf(p) === 'NotUsable'

  // Reconcile the selection against the current flag state: auto-select options
  // that became Required, drop ones that became NotUsable. This is what lets a
  // choice on an earlier step (which sets a flag) unlock a later step's options.
  useEffect(() => {
    const { flags: f, visible: vis } = computeState(steps, selected)
    const next = new Set(selected)
    let changed = false
    steps.forEach((s, i) => {
      if (!vis[i]) return
      s.groups.forEach(g => g.plugins.forEach(p => {
        const t = effType(p, f)
        if (t === 'Required' && !next.has(p.id)) { next.add(p.id); changed = true }
        if (t === 'NotUsable' && next.has(p.id)) { next.delete(p.id); changed = true }
      }))
    })
    if (changed) setSelected(next)
  }, [selected, steps])

  // Only visible steps are shown/navigated; hidden ones are skipped entirely.
  const activeSteps = useMemo(() => steps.filter((_, i) => visible[i]), [steps, visible])
  useEffect(() => {
    if (stepIdx > activeSteps.length - 1) setStepIdx(Math.max(0, activeSteps.length - 1))
  }, [activeSteps.length, stepIdx])

  const step = activeSteps[stepIdx] ?? { name: '', groups: [] }
  const isLast = stepIdx >= activeSteps.length - 1

  // The actual ids submitted: selected options in visible steps that aren't
  // NotUsable (so inert/hidden picks never reach the installer).
  const effectiveSelected = useMemo(() => {
    const out: string[] = []
    steps.forEach((s, i) => {
      if (!visible[i]) return
      s.groups.forEach(g => g.plugins.forEach(p => {
        if (selected.has(p.id) && effType(p, flags) !== 'NotUsable') out.push(p.id)
      }))
    })
    return out
  }, [steps, visible, selected, flags])

  // The plugin whose details fill the preview pane: the selected option (the one
  // last clicked, else any selected option on the step). Only when nothing is
  // selected does the hovered option drive the preview.
  const activePlugin = useMemo(() => {
    const all = step.groups.flatMap(g => g.plugins)
    const byId = (id: string | null) => all.find(p => p.id === id) ?? null
    const pinned = byId(pinnedId)
    if (pinned && selected.has(pinned.id)) return pinned
    const sel = all.filter(p => selected.has(p.id))
    if (sel.length) return sel.find(p => p.image) ?? sel[0]
    return byId(hoverId) ?? all.find(p => p.image) ?? all[0] ?? null
  }, [step, pinnedId, hoverId, selected])

  // Reset the preview focus whenever the step changes.
  useEffect(() => { setPinnedId(null); setHoverId(null) }, [stepIdx])

  // Fetch every preview image in the installer up front, in a single pass. For a
  // solid archive the decompression cost is the same whether you pull one image
  // or all of them, so grabbing everything at once makes previews instant when
  // flipping between options and steps — and avoids re-extracting per step.
  useEffect(() => {
    const entries = new Set<string>()
    for (const s of config.steps) for (const g of s.groups) for (const p of g.plugins) if (p.image) entries.add(p.image)
    if (config.moduleImage) entries.add(config.moduleImage)
    loadMany([...entries])
  }, [config, loadMany])

  const previewEntry = activePlugin?.image || config.moduleImage || ''
  const previewUri = previewEntry ? images[previewEntry] : undefined

  function toggle(g: FomodGroup, p: FomodPlugin) {
    setPinnedId(p.id)
    if (forcedOn(p) || forcedOff(p) || g.type === 'SelectAll') return
    setSelected(prev => {
      const next = new Set(prev)
      if (isRadio(g)) {
        const wasSelected = next.has(p.id)
        g.plugins.forEach(x => next.delete(x.id))
        // re-add forced-on siblings
        g.plugins.forEach(x => { if (forcedOn(x)) next.add(x.id) })
        if (!(g.type === 'SelectAtMostOne' && wasSelected)) next.add(p.id)
      } else {
        if (next.has(p.id)) next.delete(p.id)
        else next.add(p.id)
      }
      return next
    })
  }

  // Validate the current step's group constraints (over usable options only).
  const stepError = useMemo(() => {
    for (const g of step.groups) {
      const usable = g.plugins.filter(p => typeOf(p) !== 'NotUsable')
      if (usable.length === 0) continue // nothing selectable ⇒ can't block the user
      const n = usable.filter(p => selected.has(p.id)).length
      if (g.type === 'SelectExactlyOne' && n !== 1) return `"${g.name}": choose exactly one option.`
      if (g.type === 'SelectAtLeastOne' && n < 1) return `"${g.name}": choose at least one option.`
    }
    return null
  }, [step, selected, typeOf])

  return (
    <div className="fixed inset-0 bg-black/70 flex items-center justify-center z-50 p-6">
      <div className="bg-surface-1 border border-border rounded-xl w-[1160px] max-w-full h-[82vh] min-h-[540px] max-h-[860px] flex flex-col shadow-2xl overflow-hidden">
        {/* Header */}
        <div className="flex items-center justify-between px-6 py-4 border-b border-border shrink-0 bg-surface-0/40">
          <div className="min-w-0">
            <h2 className="text-base font-semibold text-text-primary truncate">{config.moduleName || 'Install Mod'}</h2>
            <p className="text-xs text-text-muted mt-0.5">
              Step {stepIdx + 1} of {activeSteps.length}{step.name ? ` — ${step.name}` : ''}
            </p>
          </div>
          <button onClick={onCancel} className="text-text-muted hover:text-text-primary transition-colors text-lg leading-none -mr-1" title="Cancel">✕</button>
        </div>

        {/* Step progress bar */}
        {activeSteps.length > 1 && (
          <div className="flex gap-1 px-6 pt-3 shrink-0">
            {activeSteps.map((s, i) => (
              <div
                key={i}
                title={s.name}
                className={[
                  'h-1 flex-1 rounded-full transition-colors',
                  i < stepIdx ? 'bg-accent' : i === stepIdx ? 'bg-accent-bright' : 'bg-border',
                ].join(' ')}
              />
            ))}
          </div>
        )}

        {/* Body: options (left) + preview (right) */}
        <div className="flex-1 min-h-0 grid grid-cols-[minmax(360px,1fr)_600px]">
          <div className="px-6 py-4 overflow-y-auto space-y-5 border-r border-border">
            {step.groups.length === 0 && (
              <p className="text-sm text-text-muted">This installer has no options on this step.</p>
            )}
            {step.groups.map((g, gi) => (
              <div key={gi}>
                <div className="flex items-baseline justify-between mb-1.5">
                  <span className="text-sm font-medium text-text-primary">{g.name}</span>
                  <span className="text-[11px] text-text-muted uppercase tracking-wider">{groupLabel(g.type)}</span>
                </div>
                <div className="space-y-1">
                  {g.plugins.map(p => {
                    const t = typeOf(p)
                    const on = selected.has(p.id)
                    const active = activePlugin?.id === p.id
                    const locked = t === 'Required' || t === 'NotUsable' || g.type === 'SelectAll'
                    return (
                      <button
                        key={p.id}
                        onClick={() => toggle(g, p)}
                        onMouseEnter={() => setHoverId(p.id)}
                        onFocus={() => setHoverId(p.id)}
                        disabled={locked}
                        className={[
                          'w-full text-left flex gap-3 px-3 py-2 rounded-md border transition-colors',
                          on ? 'border-accent/60 bg-accent/10' : 'border-border hover:border-text-muted bg-surface-0',
                          active && !on ? 'border-text-muted' : '',
                          locked ? 'opacity-60 cursor-default' : 'cursor-pointer',
                        ].join(' ')}
                      >
                        <span className={[
                          'mt-0.5 w-4 h-4 shrink-0 flex items-center justify-center border',
                          isRadio(g) ? 'rounded-full' : 'rounded-sm',
                          on ? 'bg-accent border-accent text-white' : 'border-border',
                        ].join(' ')}>
                          {on && <span className="text-[10px] leading-none">✓</span>}
                        </span>
                        <span className="min-w-0 flex-1">
                          <span className="flex items-center gap-2">
                            <span className="text-sm text-text-primary">{p.name}</span>
                            {t === 'Recommended' && <span className="text-[10px] text-success uppercase">recommended</span>}
                            {t === 'Required' && <span className="text-[10px] text-text-muted uppercase">required</span>}
                            {t === 'NotUsable' && <span className="text-[10px] text-danger uppercase">unavailable</span>}
                          </span>
                          {p.description && <span className="block text-xs text-text-muted mt-0.5 line-clamp-2">{p.description}</span>}
                        </span>
                      </button>
                    )
                  })}
                </div>
              </div>
            ))}
          </div>

          {/* Preview pane: image fills the available space; description scrolls
              in a capped area so the modal never resizes as you hover options. */}
          <div className="bg-surface-0/30 px-5 py-4 flex flex-col min-h-0">
            <div className="flex-1 min-h-0 rounded-lg border border-border bg-black/30 light:bg-black/5 overflow-hidden flex items-center justify-center">
              {previewEntry && previewUri === undefined ? (
                <Spinner large />
              ) : previewUri ? (
                <img src={previewUri} alt={activePlugin?.name ?? ''} className="max-w-full max-h-full object-contain" />
              ) : (
                <span className="text-xs text-text-muted">No preview image</span>
              )}
            </div>
            {activePlugin && (
              <div className="mt-3 shrink-0 max-h-[40%] overflow-y-auto">
                <h3 className="text-sm font-medium text-text-primary">{activePlugin.name}</h3>
                {activePlugin.description && (
                  <p className="text-xs text-text-secondary mt-1.5 leading-relaxed whitespace-pre-line">{activePlugin.description}</p>
                )}
              </div>
            )}
          </div>
        </div>

        {/* Footer */}
        <div className="px-6 py-4 border-t border-border shrink-0 bg-surface-0/40">
          {(error || stepError) && (
            <p className="text-xs text-danger mb-2 break-all">{error || stepError}</p>
          )}
          <div className="flex items-center justify-between">
            <button onClick={onCancel} className="px-3 py-1.5 text-sm text-text-secondary hover:text-text-primary transition-colors">
              Cancel
            </button>
            <div className="flex items-center gap-2">
              {stepIdx > 0 && (
                <button onClick={() => setStepIdx(i => i - 1)} disabled={installing}
                  className="px-4 py-1.5 text-sm border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors disabled:opacity-50">
                  Back
                </button>
              )}
              {!isLast ? (
                <button onClick={() => setStepIdx(i => i + 1)} disabled={!!stepError}
                  className="px-4 py-1.5 text-sm font-medium bg-accent text-white rounded hover:bg-accent-bright transition-colors disabled:opacity-50">
                  Next
                </button>
              ) : (
                <button onClick={() => onInstall(effectiveSelected)} disabled={!!stepError || installing}
                  className="px-4 py-1.5 text-sm font-medium bg-accent text-white rounded hover:bg-accent-bright transition-colors disabled:opacity-50 flex items-center gap-2">
                  {installing && <Spinner />}
                  {installing ? 'Installing…' : (confirmLabel ?? 'Install')}
                </button>
              )}
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}

function groupLabel(type: string): string {
  switch (type) {
    case 'SelectExactlyOne': return 'choose one'
    case 'SelectAtMostOne': return 'optional · one'
    case 'SelectAtLeastOne': return 'choose 1+'
    case 'SelectAll': return 'all included'
    default: return 'any'
  }
}

function Spinner({ large }: { large?: boolean }) {
  const s = large ? 20 : 12
  return (
    <svg className="animate-spin text-text-muted" width={s} height={s} viewBox="0 0 12 12" fill="none">
      <circle cx="6" cy="6" r="4.5" stroke="currentColor" strokeWidth="1.5" strokeDasharray="14 7" />
    </svg>
  )
}
