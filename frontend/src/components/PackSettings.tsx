import { useEffect, useState } from 'react'
import * as backend from '../lib/backend'
import type { Profile } from '../types'

interface Props {
  profile: Profile | null
  onClose: () => void
  onChanged?: () => void
}

export function PackSettings({ profile, onClose, onChanged }: Props) {
  const id = profile?.id ?? ''
  const [bg, setBg] = useState('')
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    if (!id) { setBg(''); return }
    let alive = true
    backend.getProfileBackground(id).then(u => { if (alive) setBg(u) }).catch(() => {})
    return () => { alive = false }
  }, [id])

  async function changeBackground() {
    if (!id) return
    setBusy(true)
    try {
      const changed = await backend.setProfileBackground(id)
      if (changed) {
        const u = await backend.getProfileBackground(id)
        setBg(u)
        onChanged?.()
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="fixed inset-0 bg-black/60 flex items-center justify-center z-50" onClick={onClose}>
      <div
        className="bg-surface-1 border border-border rounded-lg w-[520px] shadow-2xl"
        onClick={e => e.stopPropagation()}
      >
        <div className="flex items-center justify-between px-5 py-4 border-b border-border">
          <h2 className="text-base font-semibold text-text-primary">Pack Settings</h2>
          <button onClick={onClose} className="text-text-muted hover:text-text-primary transition-colors">
            <CloseIcon />
          </button>
        </div>

        <div className="px-5 py-4 space-y-4">
          <div className="space-y-1">
            <label className="text-xs font-medium text-text-secondary">Pack</label>
            <p className="text-sm text-text-primary">{profile?.name ?? '—'}</p>
          </div>

          <div className="border-t border-border pt-4 space-y-2">
            <h3 className="text-sm font-medium text-text-primary">Background image</h3>
            <p className="text-xs text-text-muted">
              Shown behind this pack in Player mode. Pick any image — it's stored with the pack.
            </p>

            {/* Preview */}
            <div className="mt-2 aspect-[16/7] rounded-lg border border-border overflow-hidden bg-surface-0">
              {bg ? (
                <div className="w-full h-full bg-cover bg-center" style={{ backgroundImage: `url(${bg})` }} />
              ) : (
                <div className="w-full h-full flex items-center justify-center bg-gradient-to-br from-accent-dim/30 via-surface-2 to-surface-0 text-text-muted">
                  <span className="text-xs">No image set</span>
                </div>
              )}
            </div>

            <div className="flex items-center gap-2 pt-1">
              <button
                onClick={changeBackground}
                disabled={busy || !id}
                className="px-3 py-1.5 text-xs font-medium border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors disabled:opacity-50 flex items-center gap-1.5"
              >
                {busy && <Spinner />}
                {bg ? 'Replace image…' : 'Choose image…'}
              </button>
            </div>
          </div>
        </div>

        <div className="flex items-center justify-end gap-3 px-5 py-4 border-t border-border">
          <button
            onClick={onClose}
            className="px-4 py-1.5 text-sm text-text-secondary hover:text-text-primary transition-colors"
          >
            Done
          </button>
        </div>
      </div>
    </div>
  )
}

function Spinner() {
  return (
    <svg className="animate-spin" width="11" height="11" viewBox="0 0 12 12" fill="none">
      <circle cx="6" cy="6" r="4.5" stroke="currentColor" strokeWidth="1.5" strokeDasharray="14 7" />
    </svg>
  )
}

function CloseIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round">
      <line x1="3" y1="3" x2="13" y2="13" />
      <line x1="13" y1="3" x2="3" y2="13" />
    </svg>
  )
}
