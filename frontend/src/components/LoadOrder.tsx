import { useCallback, useEffect, useState } from 'react'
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
  useSortable,
  verticalListSortingStrategy,
  arrayMove,
} from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import * as backend from '../lib/backend'
import type { LoadOrderEntry, MissingMod } from '../types'

// MO2-style plugin pane: one flat, master-stabilized list (exactly what gets
// written to the game's Plugins.txt). Masters sit at the top as a contiguous
// block; a normal plugin can't be dragged above them and vice-versa, matching
// MO2's hard ESM/ESP partition. Master status comes from the TES4 header flag
// (so ESM-flagged ".esp" like USSEP and every ".esl" sort correctly), not the
// file extension.
export function LoadOrder() {
  const [entries, setEntries] = useState<LoadOrderEntry[]>([])
  const [importing, setImporting] = useState(false)
  const [sorting, setSorting] = useState(false)
  const [status, setStatus] = useState<string | null>(null)
  const [warnings, setWarnings] = useState<string[]>([])
  const [missing, setMissing] = useState<MissingMod[]>([])

  const refresh = useCallback(() => {
    backend.getLoadOrder().then(setEntries).catch(() => {})
  }, [])

  useEffect(() => { refresh() }, [refresh])

  const sortWithLoot = useCallback(async () => {
    setSorting(true)
    setStatus(null)
    setWarnings([])
    setMissing([])
    try {
      const res = await backend.sortLoadOrder()
      const order = await backend.getLoadOrder()
      setEntries(order)
      setStatus(`Sorted ${res.count} plugin${res.count === 1 ? '' : 's'} with LOOT`)
      setWarnings(res.messages)
      setMissing(res.missing)
    } catch (e) {
      setStatus(String(e).replace(/^Error:\s*/, ''))
    } finally {
      setSorting(false)
    }
  }, [])

  // Open the mod's Nexus page (its masterlist URL, else a Nexus search by name)
  // so the user can click "Mod Manager Download" — the registered nxm:// handler
  // then installs it through the loader.
  const getOnNexus = useCallback((m: MissingMod) => {
    const base = m.name.replace(/\.(esp|esm|esl)$/i, '')
    const url = m.url ||
      `https://www.nexusmods.com/skyrimspecialedition/search/?gsearch=${encodeURIComponent(base)}&gsearchtype=mods`
    backend.openURL(url).catch(() => {})
  }, [])

  const importFromLoot = useCallback(async () => {
    setImporting(true)
    setStatus(null)
    try {
      const n = await backend.importLoadOrderFromLOOT()
      const order = await backend.getLoadOrder()
      setEntries(order)
      setStatus(`Imported ${n} plugin${n === 1 ? '' : 's'} from LOOT`)
    } catch (e) {
      setStatus(String(e).replace(/^Error:\s*/, ''))
    } finally {
      setImporting(false)
    }
  }, [])

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 6 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  )

  const handleDragEnd = useCallback((event: DragEndEvent) => {
    const { active, over } = event
    if (!over || active.id === over.id) return

    const oldIndex = entries.findIndex(e => e.name === active.id)
    const overIndex = entries.findIndex(e => e.name === over.id)
    if (oldIndex < 0 || overIndex < 0) return

    const dragged = entries[oldIndex]
    if (dragged.locked) return // official masters are pinned

    // Clamp the drop into the dragged plugin's partition so masters stay a
    // contiguous block at the top (MO2 behaviour), and official masters stay
    // pinned above everything else.
    const lockedCount = entries.filter(e => e.locked).length
    const masterCount = entries.filter(e => e.isMaster).length
    const min = dragged.isMaster ? lockedCount : masterCount
    const max = dragged.isMaster ? masterCount - 1 : entries.length - 1
    const target = Math.min(Math.max(overIndex, min), max)
    if (target === oldIndex) return

    const next = arrayMove(entries, oldIndex, target)
    setEntries(next)
    backend.setLoadOrder(next.map(e => e.name)).catch(() => {})
  }, [entries])

  const masterCount = entries.filter(e => e.isMaster).length
  const missingCount = entries.filter(e => e.missing && e.missing.length > 0).length

  return (
    <div className="flex flex-col h-full">
      <div className="flex items-center justify-between px-3 py-2 border-b border-border shrink-0">
        <span className="text-xs font-medium text-text-secondary uppercase tracking-wider">
          Load Order
        </span>
        <div className="flex items-center gap-2">
          <button
            onClick={sortWithLoot}
            disabled={sorting || importing || entries.length === 0}
            title="Sort this load order with the built-in LOOT engine (uses the community masterlist)"
            className="px-2 py-0.5 text-xs border border-accent/60 rounded text-accent hover:bg-accent/10 transition-colors disabled:opacity-50"
          >
            {sorting ? 'Sorting…' : 'Sort'}
          </button>
          <button
            onClick={importFromLoot}
            disabled={importing || sorting}
            title="Adopt the order the standalone LOOT app last wrote to Plugins.txt"
            className="px-2 py-0.5 text-xs border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors disabled:opacity-50"
          >
            {importing ? 'Importing…' : 'Import from LOOT'}
          </button>
          <span className="text-xs text-text-muted">{entries.length} plugins</span>
        </div>
      </div>

      {status && (
        <div className="px-3 py-1 text-xs text-text-muted border-b border-border shrink-0 truncate">
          {status}
        </div>
      )}
      {warnings.length > 0 && (
        <div className="px-3 py-1 border-b border-border shrink-0 max-h-24 overflow-y-auto">
          {warnings.map((w, i) => (
            <div key={i} className="text-xs text-warning truncate" title={w}>{w}</div>
          ))}
        </div>
      )}
      {missing.length > 0 && (
        <div className="border-b border-border shrink-0 max-h-44 overflow-y-auto">
          <div className="px-3 py-1 text-xs font-medium text-danger uppercase tracking-wider">
            Missing requirements ({missing.length})
          </div>
          {missing.map(m => (
            <div key={m.name} className="flex items-center gap-2 px-3 py-1">
              <div className="min-w-0 flex-1">
                <div className="text-xs text-text-primary font-mono truncate" title={m.name}>{m.name}</div>
                <div className="text-[10px] text-text-muted truncate" title={m.detail || m.neededBy.join(', ')}>
                  {m.detail ? m.detail : `needed by ${m.neededBy.join(', ')}`}
                </div>
              </div>
              <button
                onClick={() => getOnNexus(m)}
                title={m.url ? 'Open this mod on Nexus' : 'Search Nexus for this mod'}
                className="shrink-0 px-2 py-0.5 text-[11px] border border-accent/60 rounded text-accent hover:bg-accent/10 transition-colors"
              >
                {m.url ? 'Get on Nexus' : 'Find on Nexus'}
              </button>
            </div>
          ))}
        </div>
      )}
      {missingCount > 0 && (
        <div className="px-3 py-1 text-xs text-danger border-b border-border shrink-0 truncate">
          {missingCount} plugin{missingCount === 1 ? '' : 's'} missing a required master — the game will skip {missingCount === 1 ? 'it' : 'them'}.
        </div>
      )}

      <div className="flex-1 overflow-y-auto px-2 py-1">
        <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={handleDragEnd}>
          <SortableContext items={entries.map(e => e.name)} strategy={verticalListSortingStrategy}>
            {entries.map((entry, i) => (
              <div key={entry.name}>
                {i === masterCount && masterCount > 0 && (
                  <div className="px-2 pt-2 pb-0.5 text-[10px] text-text-muted uppercase tracking-wider">
                    Plugins
                  </div>
                )}
                {i === 0 && masterCount > 0 && (
                  <div className="px-2 pb-0.5 text-[10px] text-text-muted uppercase tracking-wider">
                    Masters
                  </div>
                )}
                <PluginRow entry={entry} index={i} />
              </div>
            ))}
          </SortableContext>
        </DndContext>

        {entries.length === 0 && (
          <div className="py-12 px-4 text-center text-text-muted text-sm">
            No plugins. Enable some mods, then their .esp/.esm/.esl files appear here.
          </div>
        )}
      </div>
    </div>
  )
}

function PluginRow({ entry, index }: { entry: LoadOrderEntry; index: number }) {
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } =
    useSortable({ id: entry.name, disabled: entry.locked })

  const style = { transform: CSS.Transform.toString(transform), transition }
  const missing = entry.missing && entry.missing.length > 0

  // Flag badge driven by the real header flag, not the extension.
  const flag = entry.isLight ? 'ESL' : entry.isMaster ? 'ESM' : 'ESP'
  const flagClass = entry.isLight
    ? 'bg-blue-900/30 light:bg-blue-100 text-blue-400 light:text-blue-700'
    : entry.isMaster
      ? 'bg-accent/20 text-accent'
      : 'bg-surface-3 text-text-secondary'

  return (
    <div
      ref={setNodeRef}
      style={style}
      title={missing ? `Missing required master(s): ${entry.missing!.join(', ')}` : undefined}
      className={[
        'flex items-center gap-2 px-2 py-1.5 rounded border mb-0.5',
        'transition-colors duration-100',
        isDragging ? 'opacity-40' : '',
        entry.locked
          ? 'bg-surface-1 border-transparent opacity-70 cursor-default'
          : 'bg-surface-1 border-transparent hover:bg-surface-2 hover:border-border',
      ].join(' ')}
    >
      {entry.locked ? (
        <span className="text-text-muted shrink-0" title="Official master — always loads first">
          <LockIcon />
        </span>
      ) : (
        <button
          {...attributes}
          {...listeners}
          className="cursor-grab active:cursor-grabbing text-text-muted hover:text-text-secondary shrink-0"
          aria-label="Drag to reorder"
        >
          <GripIcon />
        </button>
      )}

      <span className="text-xs font-mono text-text-muted w-6 text-right shrink-0">{index + 1}</span>

      <span className={['text-xs font-mono px-1 py-0.5 rounded shrink-0 w-9 text-center', flagClass].join(' ')}>
        {flag}
      </span>

      <span className={['text-sm truncate', missing ? 'text-danger' : 'text-text-primary'].join(' ')}>
        {entry.name}
      </span>

      {missing && (
        <span className="ml-auto shrink-0 text-danger" title={`Missing required master(s): ${entry.missing!.join(', ')}`}>
          <WarningIcon />
        </span>
      )}
    </div>
  )
}

function GripIcon() {
  return (
    <svg width="10" height="12" viewBox="0 0 10 12" fill="currentColor">
      <circle cx="2.5" cy="2.5" r="1.1" />
      <circle cx="7.5" cy="2.5" r="1.1" />
      <circle cx="2.5" cy="6" r="1.1" />
      <circle cx="7.5" cy="6" r="1.1" />
      <circle cx="2.5" cy="9.5" r="1.1" />
      <circle cx="7.5" cy="9.5" r="1.1" />
    </svg>
  )
}

function LockIcon() {
  return (
    <svg width="10" height="12" viewBox="0 0 12 14" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round">
      <rect x="2.5" y="6" width="7" height="6" rx="1" />
      <path d="M4 6V4.2a2 2 0 0 1 4 0V6" />
    </svg>
  )
}

function WarningIcon() {
  return (
    <svg width="12" height="12" viewBox="0 0 12 12" fill="currentColor">
      <path d="M6 1L11.2 10H.8L6 1z" />
      <rect x="5.4" y="5" width="1.2" height="2.8" fill="var(--glyph-cutout)" />
      <circle cx="6" cy="8.8" r="0.6" fill="var(--glyph-cutout)" />
    </svg>
  )
}
