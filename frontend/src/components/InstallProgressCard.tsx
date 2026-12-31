import type { InstallProgress } from '../types'

const PHASE: Record<string, { label: string; color: string }> = {
  inspect: { label: 'Inspecting', color: 'text-accent' },
  download: { label: 'Downloading', color: 'text-accent' },
  plan: { label: 'Planning', color: 'text-accent' },
  extract: { label: 'Extracting', color: 'text-accent' },
  migrate: { label: 'Migrating', color: 'text-accent' },
  write: { label: 'Packing', color: 'text-accent' },
  scan: { label: 'Scanning', color: 'text-accent' },
  done: { label: 'Done', color: 'text-success' },
}

// How many job rows to show before collapsing the rest into a summary, so a
// burst of concurrent downloads can never grow the card off-screen.
const MAX_ROWS = 4

/**
 * Live progress for one or more concurrent install/download jobs, condensed into
 * a single bottom-right card: one compact row per job, a header count when more
 * than one is running, and a "+N more" summary once the stack would get tall.
 */
export function InstallProgressStack({ jobs }: { jobs: InstallProgress[] }) {
  if (jobs.length === 0) return null
  const visible = jobs.slice(0, MAX_ROWS)
  const hidden = jobs.slice(MAX_ROWS)
  const active = jobs.filter(j => j.phase !== 'done').length

  return (
    <div className="w-[26rem] bg-surface-2 border border-border rounded-lg shadow-2xl overflow-hidden">
      {jobs.length > 1 && (
        <div className="px-3.5 py-2 border-b border-border flex items-center gap-2 bg-surface-0/40">
          {active > 0 ? <Spinner /> : <CheckIcon />}
          <span className="text-xs font-medium text-text-primary flex-1">
            {active > 0 ? `${active} operation${active > 1 ? 's' : ''} in progress` : 'Finishing up…'}
          </span>
          <span className="text-[10px] text-text-muted tabular-nums">{jobs.length} total</span>
        </div>
      )}

      <div className="divide-y divide-border/50">
        {visible.map(j => <Row key={j.id} p={j} compact={jobs.length > 1} />)}
      </div>

      {hidden.length > 0 && (
        <div className="px-3.5 py-1.5 text-[11px] text-text-muted bg-surface-0/30">
          +{hidden.length} more queued…
        </div>
      )}
    </div>
  )
}

function Row({ p, compact }: { p: InstallProgress; compact: boolean }) {
  const done = p.phase === 'done'
  const phase = PHASE[p.phase] ?? { label: p.phase, color: 'text-accent' }
  const pct = done ? 100 : p.total > 0 ? Math.round((p.current / p.total) * 100) : null
  const indeterminate = pct === null && !done

  return (
    <div className="px-3.5 py-2.5">
      <div className="flex items-center gap-2 mb-1.5">
        {done ? <CheckIcon /> : <Spinner />}
        <span className="text-[13px] font-medium text-text-primary truncate flex-1" title={p.title}>
          {p.title || 'Installing mod'}
        </span>
        <span className={`text-[9px] font-semibold uppercase tracking-wider ${phase.color}`}>
          {phase.label}
        </span>
        {pct !== null && (
          <span className="text-[10px] text-text-secondary tabular-nums w-9 text-right">{pct}%</span>
        )}
      </div>

      <div className="h-1.5 rounded-full bg-surface-0 overflow-hidden">
        <div
          className={[
            'h-full rounded-full',
            done ? 'bg-success' : 'bg-accent',
            indeterminate ? 'w-1/3 animate-pulse' : 'transition-[width] duration-150',
          ].join(' ')}
          style={pct !== null ? { width: `${pct}%` } : undefined}
        />
      </div>

      {/* Detail line — dropped when several jobs share the card to stay compact. */}
      {!compact && (
        <div className="flex items-center justify-between gap-3 mt-2 text-[11px] font-mono">
          <span className="text-text-muted truncate" title={p.message}>
            {p.message || (done ? 'Finished' : 'Working…')}
          </span>
          <span className="text-text-secondary shrink-0 tabular-nums">
            {p.total > 0 ? `${p.current.toLocaleString()} / ${p.total.toLocaleString()}` : ''}
          </span>
        </div>
      )}
    </div>
  )
}

function Spinner() {
  return (
    <svg className="animate-spin shrink-0" width="13" height="13" viewBox="0 0 12 12" fill="none">
      <circle cx="6" cy="6" r="4.5" stroke="currentColor" strokeWidth="1.5" strokeDasharray="14 7" className="text-accent" />
    </svg>
  )
}

function CheckIcon() {
  return (
    <svg width="13" height="13" viewBox="0 0 14 14" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" className="shrink-0 text-[#4ade80] light:text-success">
      <polyline points="2,7.5 5.5,11 12,3" />
    </svg>
  )
}
