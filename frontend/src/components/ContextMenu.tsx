import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'

export interface MenuItem {
  /** Visible label. Use '-' for a divider (no onClick needed). */
  label: string
  icon?: ReactNode
  onClick?: () => void
  disabled?: boolean
  danger?: boolean
  /** Tooltip — handy for explaining why an item is disabled. */
  title?: string
}

interface Props {
  x: number
  y: number
  items: MenuItem[]
  onClose: () => void
}

// A floating right-click menu rendered into document.body so it escapes any
// transformed ancestor (a dnd-kit drag transform makes position:fixed resolve
// against that ancestor, which would mis-place the menu). It closes on outside
// click, Esc, scroll or resize, and nudges itself back on-screen if it would
// overflow the viewport.
export function ContextMenu({ x, y, items, onClose }: Props) {
  const ref = useRef<HTMLDivElement>(null)
  const [pos, setPos] = useState({ x, y })

  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const r = el.getBoundingClientRect()
    let nx = x
    let ny = y
    if (x + r.width > window.innerWidth) nx = Math.max(4, window.innerWidth - r.width - 4)
    if (y + r.height > window.innerHeight) ny = Math.max(4, window.innerHeight - r.height - 4)
    setPos({ x: nx, y: ny })
  }, [x, y])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') onClose() }
    window.addEventListener('keydown', onKey)
    window.addEventListener('resize', onClose)
    window.addEventListener('scroll', onClose, true)
    return () => {
      window.removeEventListener('keydown', onKey)
      window.removeEventListener('resize', onClose)
      window.removeEventListener('scroll', onClose, true)
    }
  }, [onClose])

  return createPortal(
    <div
      className="fixed inset-0 z-50"
      onClick={onClose}
      onContextMenu={e => { e.preventDefault(); onClose() }}
    >
      <div
        ref={ref}
        style={{ left: pos.x, top: pos.y }}
        onClick={e => e.stopPropagation()}
        className="fixed min-w-[190px] py-1 rounded-md border border-border bg-surface-2 shadow-xl text-sm select-none"
      >
        {items.map((it, i) =>
          it.label === '-' ? (
            <div key={i} className="my-1 border-t border-border" />
          ) : (
            <button
              key={i}
              disabled={it.disabled}
              title={it.title}
              onClick={() => { if (!it.disabled) { onClose(); it.onClick?.() } }}
              className={[
                'w-full flex items-center gap-2.5 px-3 py-1.5 text-left transition-colors',
                it.disabled
                  ? 'text-text-muted/50 cursor-default'
                  : it.danger
                    ? 'text-danger hover:bg-danger/15'
                    : 'text-text-primary hover:bg-surface-3',
              ].join(' ')}
            >
              <span className="shrink-0 w-3.5 flex justify-center">{it.icon}</span>
              <span className="truncate">{it.label}</span>
            </button>
          ),
        )}
      </div>
    </div>,
    document.body,
  )
}
