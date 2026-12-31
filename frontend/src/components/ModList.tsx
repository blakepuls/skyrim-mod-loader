import { useEffect, useMemo, useRef, useState } from 'react'
import {
  DndContext,
  DragEndEvent,
  KeyboardSensor,
  PointerSensor,
  closestCenter,
  useSensor,
  useSensors,
} from '@dnd-kit/core'
import {
  SortableContext,
  sortableKeyboardCoordinates,
  verticalListSortingStrategy,
  arrayMove,
} from '@dnd-kit/sortable'
import type { Mod } from '../types'
import { ModCard } from './ModCard'

// Sentinel category-filter value for "mods with no category". A NUL char can't
// appear in a real Nexus category name, so it can never collide with one.
const UNCATEGORIZED = '\x00uncategorized'

interface Props {
  mods: Mod[]
  selectedModId: string | null
  onSelect: (id: string) => void
  onToggle: (id: string, enabled: boolean) => void
  onReorder: (newOrder: Mod[]) => void
  onScan: () => void
  onDelete: (id: string) => void
  onUpdate: (id: string) => void
  onReinstall: (id: string) => void
  onReconfigure: (id: string) => void
  onOpenPage: (id: string) => void
  scanError?: string | null
}

export function ModList({ mods, selectedModId, onSelect, onToggle, onReorder, onScan, onDelete, onUpdate, onReinstall, onReconfigure, onOpenPage, scanError }: Props) {
  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 6 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  )

  const [query, setQuery] = useState('')
  const [cat, setCat] = useState('')
  const listRef = useRef<HTMLDivElement>(null)
  const q = query.trim().toLowerCase()

  // Categories present in the list (from Nexus metadata), plus whether any mod
  // has none — drives the filter dropdown's options.
  const { categories, hasUncat } = useMemo(() => {
    const set = new Set<string>()
    let uncat = false
    for (const m of mods) {
      if (m.category) set.add(m.category)
      else uncat = true
    }
    return { categories: Array.from(set).sort((a, b) => a.localeCompare(b)), hasUncat: uncat }
  }, [mods])

  // Reset the filter if its category vanishes (e.g. after a rescan/delete), so
  // the list never silently shows nothing with no matching option selected.
  useEffect(() => {
    if (cat === UNCATEGORIZED ? !hasUncat : cat !== '' && !categories.includes(cat)) setCat('')
  }, [cat, categories, hasUncat])

  const filtering = q !== '' || cat !== ''

  const isMatch = useMemo(() => {
    return (m: Mod) => {
      const textOk = q === '' || m.name.toLowerCase().includes(q) || m.id.toLowerCase().includes(q)
      const catOk = cat === '' || (cat === UNCATEGORIZED ? !m.category : m.category === cat)
      return textOk && catOk
    }
  }, [q, cat])

  const matchCount = useMemo(() => (filtering ? mods.filter(isMatch).length : 0), [filtering, mods, isMatch])
  const firstMatchId = useMemo(() => (filtering ? mods.find(isMatch)?.id : undefined), [filtering, mods, isMatch])

  // Jump the scroll to the top-most matching mod whenever the query changes.
  useEffect(() => {
    if (!firstMatchId || !listRef.current) return
    const el = listRef.current.querySelector(`[data-mod-id="${CSS.escape(firstMatchId)}"]`)
    el?.scrollIntoView({ block: 'center', behavior: 'smooth' })
  }, [firstMatchId])

  function handleDragEnd(event: DragEndEvent) {
    const { active, over } = event
    if (!over || active.id === over.id) return
    const oldIndex = mods.findIndex(m => m.id === active.id)
    const newIndex = mods.findIndex(m => m.id === over.id)
    onReorder(arrayMove(mods, oldIndex, newIndex))
  }

  const enabledCount = mods.filter(m => m.enabled).length

  return (
    <div className="flex flex-col h-full">
      {/* Header */}
      <div className="flex items-center justify-between px-3 py-2 border-b border-border shrink-0">
        <span className="text-xs font-medium text-text-secondary uppercase tracking-wider">
          Mods
        </span>
        <div className="flex items-center gap-2">
          <span className="text-xs text-text-muted">
            {enabledCount}/{mods.length} enabled
          </span>
          <button
            onClick={onScan}
            title="Rescan the mods directory"
            className="flex items-center gap-1 text-xs text-text-secondary hover:text-text-primary border border-border hover:border-text-secondary rounded px-2 py-0.5 transition-colors"
          >
            <RefreshIcon />
            Scan
          </button>
        </div>
      </div>

      {/* Search + category filter */}
      <div className="flex items-center gap-1.5 px-3 py-1.5 border-b border-border shrink-0">
        {categories.length > 0 && (
          <select
            value={cat}
            onChange={e => setCat(e.target.value)}
            title="Filter by category"
            className="shrink-0 max-w-[8rem] bg-surface-1 border border-border rounded px-1.5 py-1 text-xs text-text-secondary focus:outline-none focus:border-text-secondary"
          >
            <option value="">All categories</option>
            {categories.map(c => (
              <option key={c} value={c}>{c}</option>
            ))}
            {hasUncat && <option value={UNCATEGORIZED}>Uncategorized</option>}
          </select>
        )}
        <div className="relative flex-1">
          <SearchIcon />
          <input
            type="text"
            value={query}
            onChange={e => setQuery(e.target.value)}
            onKeyDown={e => { if (e.key === 'Escape') setQuery('') }}
            placeholder="Search mods…"
            className="w-full bg-surface-1 border border-border rounded pl-7 pr-16 py-1 text-xs text-text-primary placeholder:text-text-muted focus:outline-none focus:border-text-secondary"
          />
          {filtering && (
            <div className="absolute inset-y-0 right-2 flex items-center gap-1.5">
              <span className="text-[10px] text-text-muted tabular-nums">{matchCount} match{matchCount === 1 ? '' : 'es'}</span>
              {q !== '' && (
                <button
                  onClick={() => setQuery('')}
                  className="text-text-muted hover:text-text-primary"
                  aria-label="Clear search"
                  title="Clear (Esc)"
                >
                  <ClearIcon />
                </button>
              )}
            </div>
          )}
        </div>
      </div>

      {/* Column labels */}
      <div className="flex items-center gap-3 px-3 py-1 border-b border-border shrink-0">
        <span className="w-5 shrink-0" />
        <span className="text-xs text-text-muted w-6 text-right shrink-0">#</span>
        <span className="w-4 shrink-0" />
        <span className="text-xs text-text-muted flex-1">Name</span>
        <span className="text-xs text-text-muted w-16 text-right">Files</span>
      </div>

      {/* Sortable list */}
      <div ref={listRef} className="flex-1 overflow-y-auto px-2 py-1 space-y-0.5">
        <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={handleDragEnd}>
          <SortableContext items={mods.map(m => m.id)} strategy={verticalListSortingStrategy}>
            {mods.map(mod => (
              <ModCard
                key={mod.id}
                mod={mod}
                selected={mod.id === selectedModId}
                dimmed={filtering && !isMatch(mod)}
                onSelect={() => onSelect(mod.id)}
                onToggle={enabled => onToggle(mod.id, enabled)}
                onDelete={() => onDelete(mod.id)}
                onUpdate={() => onUpdate(mod.id)}
                onReinstall={() => onReinstall(mod.id)}
                onReconfigure={() => onReconfigure(mod.id)}
                onOpenPage={() => onOpenPage(mod.id)}
              />
            ))}
          </SortableContext>
        </DndContext>

        {filtering && matchCount === 0 && mods.length > 0 && (
          <div className="py-6 px-4 text-center text-text-muted text-xs">
            No mods match {[
              q !== '' ? `“${query.trim()}”` : '',
              cat === UNCATEGORIZED ? 'Uncategorized' : cat !== '' ? `“${cat}”` : '',
            ].filter(Boolean).join(' · ')}.
          </div>
        )}

        {mods.length === 0 && (
          <div className="py-12 px-4 text-center text-text-muted text-sm space-y-2">
            <p>No mods found.</p>
            <p>
              <span className="text-text-secondary">Drag a mod's .zip / .7z / .rar onto this window</span> to
              install it (FOMOD installers show an options wizard). Or drop mod folders into your
              mods directory — set it in Settings — and click Scan.
            </p>
            {scanError && (
              <p className="text-warning font-mono text-xs whitespace-pre-wrap break-all">{scanError}</p>
            )}
          </div>
        )}
      </div>
    </div>
  )
}

function RefreshIcon() {
  return (
    <svg width="11" height="11" viewBox="0 0 12 12" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round">
      <path d="M10.5 6a4.5 4.5 0 1 1-1.32-3.18" />
      <polyline points="10.5,1 10.5,3.5 8,3.5" />
    </svg>
  )
}

function SearchIcon() {
  return (
    <svg
      width="12" height="12" viewBox="0 0 12 12" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round"
      className="absolute z-10 left-2 top-1/2 -translate-y-1/2 text-text-muted pointer-events-none"
    >
      <circle cx="5" cy="5" r="3.3" />
      <path d="M7.5 7.5L10.5 10.5" />
    </svg>
  )
}

function ClearIcon() {
  return (
    <svg width="11" height="11" viewBox="0 0 12 12" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round">
      <path d="M3 3l6 6M9 3l-6 6" />
    </svg>
  )
}
