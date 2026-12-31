import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import * as backend from '../lib/backend'
import type { GameIniFiles, GameSetting } from '../types'
import { IniEditor } from './IniEditor'

const RES_PRESETS = [
  { label: '1920 × 1080', w: '1920', h: '1080' },
  { label: '2560 × 1440', w: '2560', h: '1440' },
  { label: '3840 × 2160', w: '3840', h: '2160' },
  { label: '3440 × 1440', w: '3440', h: '1440' },
  { label: '1366 × 768', w: '1366', h: '768' },
]

const EMPTY: GameIniFiles = { skyrim: '', prefs: '' }

export function GameSettings() {
  const [defs, setDefs] = useState<GameSetting[]>([])
  const [values, setValues] = useState<Record<string, string>>({})
  const [files, setFiles] = useState<GameIniFiles>(EMPTY)
  const [initial, setInitial] = useState<GameIniFiles>(EMPTY)
  const [activeFile, setActiveFile] = useState<'skyrim' | 'prefs'>('skyrim')
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [saved, setSaved] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const filesRef = useRef<GameIniFiles>(EMPTY)
  const readTimer = useRef<ReturnType<typeof setTimeout> | null>(null)

  const setFilesBoth = useCallback((f: GameIniFiles) => {
    filesRef.current = f
    setFiles(f)
  }, [])

  const valuesOf = (settings: GameSetting[]) => {
    const v: Record<string, string> = {}
    for (const d of settings) v[d.id] = d.value
    return v
  }

  useEffect(() => {
    ;(async () => {
      setLoading(true)
      setError(null)
      try {
        const f = await backend.getGameIniFiles()
        const s = await backend.readGameSettings(f)
        setDefs(s)
        setValues(valuesOf(s))
        setFilesBoth(f)
        setInitial(f)
      } catch (e) {
        setError(String(e))
      } finally {
        setLoading(false)
      }
    })()
    return () => {
      if (readTimer.current) clearTimeout(readTimer.current)
    }
  }, [setFilesBoth])

  // A control changed → update its value instantly, then fold the change into
  // the raw file text so the embedded editor reflects it.
  const apply = useCallback(async (patch: Record<string, string>) => {
    setValues(v => ({ ...v, ...patch }))
    try {
      const next = await backend.applyGameSettings(filesRef.current, patch)
      setFilesBoth(next)
    } catch (e) {
      setError(String(e))
    }
  }, [setFilesBoth])

  // The raw text changed → re-derive the controls from it (debounced).
  const onRawEdit = useCallback((name: 'skyrim' | 'prefs', text: string) => {
    const next = { ...filesRef.current, [name]: text }
    setFilesBoth(next)
    if (readTimer.current) clearTimeout(readTimer.current)
    readTimer.current = setTimeout(async () => {
      try {
        const s = await backend.readGameSettings(next)
        setValues(valuesOf(s))
      } catch {
        // mid-edit text may be momentarily unparseable — ignore
      }
    }, 250)
  }, [setFilesBoth])

  const dirty = files.skyrim !== initial.skyrim || files.prefs !== initial.prefs

  async function handleSave() {
    if (!dirty) return
    setSaving(true)
    setError(null)
    try {
      await backend.saveGameIniFiles(filesRef.current)
      setInitial(filesRef.current)
      setSaved(true)
      setTimeout(() => setSaved(false), 2000)
    } catch (e) {
      setError(String(e))
    } finally {
      setSaving(false)
    }
  }

  const groups = useMemo(() => {
    const order: string[] = []
    const byGroup: Record<string, GameSetting[]> = {}
    for (const d of defs) {
      if (!byGroup[d.group]) {
        byGroup[d.group] = []
        order.push(d.group)
      }
      byGroup[d.group].push(d)
    }
    return order.map(name => ({ name, items: byGroup[name] }))
  }, [defs])

  return (
    <div className="flex-1 flex flex-col min-w-0">
      {/* Header */}
      <div className="flex items-center justify-between px-6 py-3 border-b border-border shrink-0">
        <div>
          <h2 className="text-base font-semibold text-text-primary">Game Settings</h2>
          <p className="text-xs text-text-muted mt-0.5">
            Skyrim.ini &amp; SkyrimPrefs.ini · saved per pack · applied the next time you launch Skyrim
          </p>
        </div>
        <div className="flex items-center gap-3">
          {dirty && <span className="text-xs text-warning">Unsaved changes</span>}
          <button
            onClick={handleSave}
            disabled={saving || !dirty}
            className="px-4 py-1.5 text-sm font-medium bg-accent text-white rounded hover:bg-accent-bright transition-colors disabled:opacity-40 disabled:cursor-not-allowed flex items-center gap-2"
          >
            {saving && <Spinner />}
            {saved ? 'Saved!' : saving ? 'Saving…' : 'Save'}
          </button>
        </div>
      </div>

      {error && (
        <div className="px-6 py-2 bg-danger/10 border-b border-danger/30 text-xs text-danger font-mono whitespace-pre-wrap break-all">
          {error}
        </div>
      )}

      {loading ? (
        <p className="text-sm text-text-muted px-6 py-4">Loading…</p>
      ) : (
        <div className="flex-1 flex min-h-0">
          {/* Quick controls — left */}
          <div className="w-[460px] shrink-0 border-r border-border overflow-y-auto px-6 py-4">
            <div className="space-y-7">
              {groups.map(g => (
                <section key={g.name}>
                  <h3 className="text-xs font-semibold uppercase tracking-wider text-text-secondary mb-2">
                    {g.name}
                  </h3>
                  <div>{renderGroup(g.items, values, apply)}</div>
                </section>
              ))}
            </div>
          </div>

          {/* Raw INI editor — right */}
          <div className="flex-1 flex flex-col min-w-0">
            <div className="flex items-center gap-1 px-3 py-2 border-b border-border shrink-0">
              <FileTab active={activeFile === 'skyrim'} onClick={() => setActiveFile('skyrim')}>Skyrim.ini</FileTab>
              <FileTab active={activeFile === 'prefs'} onClick={() => setActiveFile('prefs')}>SkyrimPrefs.ini</FileTab>
              <span className="ml-auto text-[11px] text-text-muted pr-1">Edits here update the controls</span>
            </div>
            <IniEditor
              value={activeFile === 'skyrim' ? files.skyrim : files.prefs}
              onChange={text => onRawEdit(activeFile, text)}
              placeholder={`(${activeFile === 'skyrim' ? 'Skyrim.ini' : 'SkyrimPrefs.ini'} is empty — edits will create it)`}
            />
          </div>
        </div>
      )}
    </div>
  )
}

// renderGroup handles the one composite control (resolution = width + height)
// and otherwise renders each setting on its own row.
function renderGroup(items: GameSetting[], values: Record<string, string>, apply: (patch: Record<string, string>) => void) {
  const width = items.find(i => i.id === 'resWidth')
  const height = items.find(i => i.id === 'resHeight')
  const rest = items.filter(i => i.id !== 'resWidth' && i.id !== 'resHeight')

  return (
    <>
      {width && height && (
        <Resolution width={values.resWidth} height={values.resHeight} apply={apply} />
      )}
      {rest.map(d => (
        <Row key={d.id} label={d.label} help={d.help}>
          <Control def={d} value={values[d.id]} onChange={v => apply({ [d.id]: v })} />
        </Row>
      ))}
    </>
  )
}

function Row({ label, help, children }: { label: string; help?: string; children: React.ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-5 min-h-[44px] py-2 border-b border-border/40">
      <div className="min-w-0">
        <div className="text-sm text-text-primary">{label}</div>
        {help && <div className="text-xs text-text-muted mt-0.5">{help}</div>}
      </div>
      <div className="shrink-0">{children}</div>
    </div>
  )
}

function Control({ def, value, onChange }: { def: GameSetting; value: string; onChange: (v: string) => void }) {
  if (def.type === 'bool') return <Toggle on={value === '1'} onChange={v => onChange(v ? '1' : '0')} />
  if (def.type === 'enum') return <Segmented options={def.options ?? []} value={value} onChange={onChange} />
  if (def.min != null && def.max != null) {
    return <Slider value={value} min={def.min} max={def.max} float={def.type === 'float'} unit={def.unit} onChange={onChange} />
  }
  return <NumberInput value={value} unit={def.unit} onChange={onChange} />
}

function Resolution({ width, height, apply }: { width: string; height: string; apply: (patch: Record<string, string>) => void }) {
  return (
    <div className="py-2 border-b border-border/40 space-y-2">
      <div className="flex items-center justify-between gap-5 min-h-[28px]">
        <div className="text-sm text-text-primary">Resolution</div>
        <div className="flex items-center gap-2">
          <NumberInput value={width} onChange={v => apply({ resWidth: v })} />
          <span className="text-text-muted">×</span>
          <NumberInput value={height} onChange={v => apply({ resHeight: v })} />
        </div>
      </div>
      <div className="flex flex-wrap gap-1.5 justify-end">
        {RES_PRESETS.map(p => {
          const active = width === p.w && height === p.h
          return (
            <button
              key={p.label}
              onClick={() => apply({ resWidth: p.w, resHeight: p.h })}
              className={[
                'px-2 py-0.5 rounded text-xs border transition-colors',
                active
                  ? 'border-accent/50 text-accent bg-accent/10'
                  : 'border-border text-text-secondary hover:text-text-primary hover:border-text-secondary',
              ].join(' ')}
            >
              {p.label}
            </button>
          )
        })}
      </div>
    </div>
  )
}

function Toggle({ on, onChange }: { on: boolean; onChange: (v: boolean) => void }) {
  return (
    <button
      onClick={() => onChange(!on)}
      role="switch"
      aria-checked={on}
      className={[
        'relative w-9 h-5 rounded-full transition-colors shrink-0',
        on ? 'bg-accent' : 'bg-surface-3',
      ].join(' ')}
    >
      <span
        className={[
          'absolute top-0.5 left-0.5 w-4 h-4 rounded-full bg-white shadow transition-transform',
          on ? 'translate-x-4' : 'translate-x-0',
        ].join(' ')}
      />
    </button>
  )
}

function Segmented({ options, value, onChange }: { options: { label: string; value: string }[]; value: string; onChange: (v: string) => void }) {
  return (
    <div className="flex items-center rounded border border-border overflow-hidden">
      {options.map((o, i) => (
        <button
          key={o.value}
          onClick={() => onChange(o.value)}
          className={[
            'px-2.5 py-1 text-sm transition-colors',
            i > 0 ? 'border-l border-border' : '',
            value === o.value ? 'bg-accent text-white' : 'text-text-secondary hover:text-text-primary hover:bg-surface-2',
          ].join(' ')}
        >
          {o.label}
        </button>
      ))}
    </div>
  )
}

// fmt keeps float labels short so the value box never reflows mid-drag.
function fmt(value: string, float: boolean): string {
  if (!float) return value
  const n = parseFloat(value)
  return isNaN(n) ? value : n.toFixed(2)
}

function Slider({ value, min, max, float, unit, onChange }: { value: string; min: number; max: number; float: boolean; unit?: string; onChange: (v: string) => void }) {
  // Track the thumb locally for instant feedback, committing upstream on release
  // so we don't re-render the raw editor on every drag tick.
  const [local, setLocal] = useState(value)
  useEffect(() => { setLocal(value) }, [value])

  const commit = (v: string) => onChange(fmt(v, float))

  return (
    <div className="flex items-center gap-3">
      <input
        type="range"
        min={min}
        max={max}
        step={float ? 0.05 : 1}
        value={local || String(min)}
        onChange={e => setLocal(e.target.value)}
        onMouseUp={e => commit((e.target as HTMLInputElement).value)}
        onKeyUp={e => commit((e.target as HTMLInputElement).value)}
        onTouchEnd={e => commit((e.target as HTMLInputElement).value)}
        className="w-36 accent-accent"
      />
      <span className="text-sm text-text-primary font-mono w-16 text-right tabular-nums whitespace-nowrap">
        {fmt(local, float)}{unit ? ` ${unit}` : ''}
      </span>
    </div>
  )
}

function NumberInput({ value, unit, onChange }: { value: string; unit?: string; onChange: (v: string) => void }) {
  return (
    <div className="flex items-center gap-1.5">
      <input
        type="number"
        value={value}
        onChange={e => onChange(e.target.value)}
        className="w-24 bg-surface-0 border border-border rounded px-2.5 py-1 text-sm text-text-primary text-right focus:outline-none focus:border-accent font-mono"
      />
      {unit && <span className="text-xs text-text-muted w-5">{unit}</span>}
    </div>
  )
}

function FileTab({ active, onClick, children }: { active: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button
      onClick={onClick}
      className={[
        'px-3 py-1 rounded text-xs font-medium transition-colors',
        active ? 'bg-surface-2 text-text-primary' : 'text-text-secondary hover:text-text-primary',
      ].join(' ')}
    >
      {children}
    </button>
  )
}

function Spinner() {
  return (
    <svg className="animate-spin" width="11" height="11" viewBox="0 0 12 12" fill="none">
      <circle cx="6" cy="6" r="4.5" stroke="currentColor" strokeWidth="1.5" strokeDasharray="14 7" />
    </svg>
  )
}
