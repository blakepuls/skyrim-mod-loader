import { useState } from 'react'
import { useSortable } from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import type { Mod } from '../types'
import { ContextMenu, type MenuItem } from './ContextMenu'

interface Props {
  mod: Mod
  selected: boolean
  dimmed?: boolean
  onSelect: () => void
  onToggle: (enabled: boolean) => void
  onDelete: () => void
  onUpdate: () => void
  onReinstall: () => void
  onReconfigure: () => void
  onOpenPage: () => void
}

export function ModCard({ mod, selected, dimmed = false, onSelect, onToggle, onDelete, onUpdate, onReinstall, onReconfigure, onOpenPage }: Props) {
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } =
    useSortable({ id: mod.id })

  const [menu, setMenu] = useState<{ x: number; y: number } | null>(null)

  const style = {
    transform: CSS.Transform.toString(transform),
    transition,
  }

  const isNexus = mod.source === 'nexus'
  const menuItems: MenuItem[] = [
    { label: mod.enabled ? 'Disable' : 'Enable', icon: <CheckIcon />, onClick: () => onToggle(!mod.enabled) },
    { label: '-' },
    {
      label: 'Reinstall from Nexus',
      icon: <ReinstallIcon />,
      onClick: onReinstall,
      disabled: !isNexus,
      title: isNexus
        ? 'Re-download this exact version from Nexus and reinstall it (repairs missing/corrupt files, replays FOMOD choices)'
        : "No Nexus provenance for this mod — install it from Nexus (or backfill in Settings) to enable reinstall",
    },
    ...(isNexus && mod.fomod
      ? [{
          label: 'Reconfigure FOMOD options…',
          icon: <SlidersIcon />,
          onClick: onReconfigure,
          title: 'Re-download and reopen the installer wizard to change which options are installed',
        }]
      : []),
    ...(mod.updateAvailable ? [{ label: 'Update to latest', icon: <UpIcon />, onClick: onUpdate }] : []),
    ...(isNexus ? [{ label: 'Open Nexus page', icon: <LinkIcon />, onClick: onOpenPage }] : []),
    { label: '-' },
    { label: 'Delete', icon: <TrashIcon />, onClick: onDelete, danger: true },
  ]

  return (
    <div
      ref={setNodeRef}
      style={style}
      data-mod-id={mod.id}
      onClick={onSelect}
      onContextMenu={e => { e.preventDefault(); onSelect(); setMenu({ x: e.clientX, y: e.clientY }) }}
      className={[
        'flex items-center gap-3 px-3 py-2 rounded cursor-pointer select-none border',
        'transition-[opacity,background-color,border-color] duration-100',
        isDragging ? 'opacity-40' : '',
        selected
          ? 'bg-surface-3 border-accent/50'
          : 'bg-surface-1 border-transparent hover:bg-surface-2 hover:border-border',
        // Search dims non-matches but keeps them usable; combine with the
        // disabled dim without dropping below readable.
        dimmed ? 'opacity-30 hover:opacity-100' : !mod.enabled ? 'opacity-50' : '',
      ].join(' ')}
    >
      {/* Drag handle */}
      <button
        {...attributes}
        {...listeners}
        onClick={e => e.stopPropagation()}
        className="cursor-grab active:cursor-grabbing text-text-muted hover:text-text-secondary p-0.5 shrink-0"
        aria-label="Drag to reorder"
      >
        <GripIcon />
      </button>

      {/* Priority badge */}
      <span className="text-xs font-mono text-text-muted w-6 text-right shrink-0">
        {mod.priority + 1}
      </span>

      {/* Enable toggle */}
      <button
        onClick={e => { e.stopPropagation(); onToggle(!mod.enabled) }}
        className={[
          'w-4 h-4 rounded-sm border shrink-0 flex items-center justify-center transition-colors',
          mod.enabled
            ? 'bg-accent border-accent text-white'
            : 'bg-transparent border-border text-transparent hover:border-text-secondary',
        ].join(' ')}
        aria-label={mod.enabled ? 'Disable mod' : 'Enable mod'}
      >
        {mod.enabled && <CheckIcon />}
      </button>

      {/* Name */}
      <span className="flex-1 text-sm text-text-primary truncate flex items-center gap-1.5 min-w-0">
        <span className="truncate">{mod.name}</span>
        {mod.updateAvailable && (
          <button
            onClick={e => { e.stopPropagation(); onUpdate() }}
            title="A newer version is available on Nexus — click to update"
            className="shrink-0 text-[10px] font-medium text-accent bg-accent/15 hover:bg-accent/25 rounded px-1 py-0.5 leading-none transition-colors"
          >
            update
          </button>
        )}
        {mod.version && !mod.updateAvailable && (
          <span className="shrink-0 text-[10px] text-text-muted font-mono">v{mod.version}</span>
        )}
        {mod.category && (
          <span
            title={`Category: ${mod.category}`}
            className="shrink-0 text-[10px] text-text-secondary bg-surface-3 rounded px-1 py-0.5 leading-none"
          >
            {mod.category}
          </span>
        )}
      </span>

      {/* Conflict indicator */}
      {mod.conflictCount > 0 && (
        <span
          title={`${mod.conflictCount} file conflict${mod.conflictCount !== 1 ? 's' : ''}`}
          className="text-xs text-warning shrink-0 flex items-center gap-1"
        >
          <WarningIcon />
          {mod.conflictCount}
        </span>
      )}

      {/* File count */}
      <span className="text-xs text-text-muted shrink-0 w-16 text-right">
        {mod.fileCount.toLocaleString()} files
      </span>

      {/* Actions menu (also available via right-click anywhere on the row) */}
      <button
        onClick={e => { e.stopPropagation(); const r = e.currentTarget.getBoundingClientRect(); setMenu({ x: r.right, y: r.bottom }) }}
        title="Actions (or right-click the mod)"
        className="shrink-0 text-text-muted hover:text-text-primary p-0.5 transition-colors"
        aria-label="Mod actions"
      >
        <DotsIcon />
      </button>

      {menu && (
        <ContextMenu x={menu.x} y={menu.y} items={menuItems} onClose={() => setMenu(null)} />
      )}
    </div>
  )
}

function ReinstallIcon() {
  return (
    <svg width="13" height="13" viewBox="0 0 14 14" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round">
      <path d="M12 7a5 5 0 1 1-1.46-3.54" />
      <polyline points="12,1.5 12,4 9.5,4" />
    </svg>
  )
}

function SlidersIcon() {
  return (
    <svg width="13" height="13" viewBox="0 0 14 14" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round">
      <line x1="2" y1="4" x2="12" y2="4" />
      <line x1="2" y1="10" x2="12" y2="10" />
      <circle cx="5" cy="4" r="1.6" fill="currentColor" />
      <circle cx="9" cy="10" r="1.6" fill="currentColor" />
    </svg>
  )
}

function UpIcon() {
  return (
    <svg width="13" height="13" viewBox="0 0 14 14" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round">
      <line x1="7" y1="11.5" x2="7" y2="2.5" />
      <polyline points="3.5,6 7,2.5 10.5,6" />
    </svg>
  )
}

function LinkIcon() {
  return (
    <svg width="13" height="13" viewBox="0 0 14 14" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round">
      <path d="M7.5 3.5h3v3" />
      <path d="M10.5 3.5l-5 5" />
      <path d="M9 8.5v2.5h-6v-6h2.5" />
    </svg>
  )
}

function DotsIcon() {
  return (
    <svg width="14" height="14" viewBox="0 0 14 14" fill="currentColor">
      <circle cx="7" cy="2.5" r="1.2" />
      <circle cx="7" cy="7" r="1.2" />
      <circle cx="7" cy="11.5" r="1.2" />
    </svg>
  )
}

function TrashIcon() {
  return (
    <svg width="13" height="13" viewBox="0 0 14 14" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round">
      <path d="M2.5 3.5h9M5.5 3.5V2.2h3v1.3M3.4 3.5l.5 8h6.2l.5-8" />
      <path d="M6 6v3.5M8 6v3.5" />
    </svg>
  )
}

function GripIcon() {
  return (
    <svg width="12" height="14" viewBox="0 0 12 14" fill="currentColor">
      <circle cx="3" cy="3" r="1.2" />
      <circle cx="9" cy="3" r="1.2" />
      <circle cx="3" cy="7" r="1.2" />
      <circle cx="9" cy="7" r="1.2" />
      <circle cx="3" cy="11" r="1.2" />
      <circle cx="9" cy="11" r="1.2" />
    </svg>
  )
}

function CheckIcon() {
  return (
    <svg width="10" height="10" viewBox="0 0 10 10" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
      <polyline points="1.5,5 4,8 8.5,2" />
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
