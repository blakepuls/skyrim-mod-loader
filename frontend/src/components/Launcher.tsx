import { useEffect, useState } from 'react'
import * as backend from '../lib/backend'
import { ThemeToggle } from './ThemeToggle'
import type { Profile } from '../types'

interface Props {
  profiles: Profile[]
  onReload: () => void | Promise<void>
  onEnter: (profile: Profile) => void
}

export function Launcher({ profiles, onReload, onEnter }: Props) {
  const [creating, setCreating] = useState(false)
  const [newName, setNewName] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  async function handleCreate() {
    const name = newName.trim()
    if (!name) return
    setError(null)
    try {
      const profile = await backend.createProfile(name)
      setNewName('')
      setCreating(false)
      await backend.switchProfile(profile.id)
      await onReload()
      onEnter({ ...profile, isActive: true })
    } catch (e) {
      setError(String(e))
    }
  }

  async function handleImport() {
    setError(null)
    setBusy(true)
    try {
      const name = await backend.importPack()
      await onReload()
      if (name) {
        const list = await backend.getProfiles()
        const imported = list.find(p => p.isActive) ?? null
        if (imported) onEnter(imported)
      }
    } catch (e) {
      setError(String(e))
    } finally {
      setBusy(false)
    }
  }

  async function handleDelete(id: string) {
    const p = profiles.find(x => x.id === id)
    if (!window.confirm(`Delete pack "${p?.name ?? id}"?\n\nThis removes the profile (load order + enabled state). Your installed mod files are not deleted.`)) {
      return
    }
    try {
      await backend.deleteProfile(id)
      await onReload()
    } catch (e) {
      setError(String(e))
    }
  }

  return (
    <div className="h-full w-full overflow-y-auto">
      {/* Drag region for the frameless window */}
      <div className="h-10 w-full shrink-0" style={{ WebkitAppRegion: 'drag' } as React.CSSProperties} />

      <div className="max-w-6xl mx-auto px-10 pb-20">
        <header className="mb-10 mt-4 flex items-end justify-between gap-6">
          <div>
            <p className="text-xs font-semibold tracking-[0.35em] text-accent-bright/80 uppercase mb-2">
              Skyrim Mod Loader
            </p>
            <h1 className="text-4xl font-bold tracking-tight text-text-primary">Your Packs</h1>
            <p className="text-text-secondary mt-2">Pick a pack to play, or forge a new one.</p>
          </div>

          <div
            className="flex items-center gap-2 shrink-0"
            style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
          >
            <ThemeToggle />
            <button
              onClick={handleImport}
              disabled={busy}
              className="flex items-center gap-2 px-4 py-2.5 rounded-lg bg-surface-2 border border-border text-sm text-text-secondary hover:text-text-primary hover:border-accent/40 transition-all disabled:opacity-50"
            >
              <ImportIcon /> {busy ? 'Importing…' : 'Import pack'}
            </button>
            <button
              onClick={() => { setCreating(true); setError(null) }}
              className="flex items-center gap-2 px-4 py-2.5 rounded-lg bg-accent text-white text-sm font-semibold shadow-glow hover:bg-accent-bright transition-all"
            >
              <PlusIcon /> New pack
            </button>
          </div>
        </header>

        {error && (
          <div className="mb-6 px-4 py-2.5 rounded-lg border border-danger/40 bg-danger/10 text-danger text-sm">
            {error}
          </div>
        )}

        <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-6">
          {creating && (
            <CreateCard
              value={newName}
              onChange={setNewName}
              onSubmit={handleCreate}
              onCancel={() => { setCreating(false); setNewName('') }}
            />
          )}

          {profiles.map(p => (
            <PackCard
              key={p.id}
              profile={p}
              onEnter={() => onEnter(p)}
              onDelete={() => handleDelete(p.id)}
              canDelete={profiles.length > 1 && !p.isActive}
            />
          ))}
        </div>
      </div>
    </div>
  )
}

function CreateCard({
  value,
  onChange,
  onSubmit,
  onCancel,
}: {
  value: string
  onChange: (v: string) => void
  onSubmit: () => void
  onCancel: () => void
}) {
  return (
    <div className="rounded-2xl border border-accent/40 bg-surface-1 p-5 flex flex-col justify-center gap-4 min-h-[200px] shadow-glow-sm">
      <div className="flex items-center gap-2 text-accent-bright">
        <PlusIcon />
        <span className="text-sm font-semibold">Name your pack</span>
      </div>
      <input
        autoFocus
        value={value}
        onChange={e => onChange(e.target.value)}
        onKeyDown={e => {
          if (e.key === 'Enter') onSubmit()
          if (e.key === 'Escape') onCancel()
        }}
        placeholder="e.g. Cinematic Survival"
        className="bg-surface-3 border border-border rounded-lg px-3 py-2.5 text-sm text-text-primary placeholder:text-text-muted focus:outline-none focus:border-accent transition-colors"
      />
      <div className="flex gap-2">
        <button
          onClick={onSubmit}
          className="flex-1 px-3 py-2 rounded-lg bg-accent text-white text-sm font-semibold shadow-glow hover:bg-accent-bright transition-all"
        >
          Create & enter
        </button>
        <button
          onClick={onCancel}
          className="px-3 py-2 rounded-lg border border-border text-sm text-text-secondary hover:text-text-primary transition-colors"
        >
          Cancel
        </button>
      </div>
    </div>
  )
}

function PackCard({
  profile,
  onEnter,
  onDelete,
  canDelete,
}: {
  profile: Profile
  onEnter: () => void
  onDelete: () => void
  canDelete: boolean
}) {
  const bg = useBackground(profile.id, profile.hasBackground)

  return (
    <div className="group relative">
      <button
        onClick={onEnter}
        className={[
          'relative w-full text-left rounded-2xl overflow-hidden min-h-[200px] flex flex-col justify-end',
          'border bg-surface-1 transition-all duration-200',
          'hover:-translate-y-1 hover:shadow-glow-lg',
          profile.isActive ? 'border-accent/60 shadow-glow' : 'border-border hover:border-accent/40',
        ].join(' ')}
      >
        {/* Background image or themed placeholder */}
        {bg ? (
          <div
            className="absolute inset-0 bg-cover bg-center transition-transform duration-300 group-hover:scale-[1.04]"
            style={{ backgroundImage: `url(${bg})` }}
          />
        ) : (
          <div className="absolute inset-0 bg-gradient-to-br from-accent-dim/40 via-surface-2 to-surface-0">
            <div className="absolute inset-0 flex items-center justify-center opacity-20">
              <MountainGlyph />
            </div>
          </div>
        )}

        {/* Scrim for legibility */}
        <div className="absolute inset-0 bg-gradient-to-t from-surface-0 via-surface-0/40 to-transparent" />

        <div className="relative p-5">
          <div className="flex items-center gap-2 mb-1.5">
            <h2 className="text-xl font-bold text-text-primary drop-shadow">{profile.name}</h2>
            {profile.isActive && (
              <span className="text-[10px] font-semibold uppercase tracking-wider px-2 py-0.5 rounded-full bg-accent text-white shadow-glow-sm">
                Active
              </span>
            )}
          </div>
          <div className="flex items-center gap-1.5 text-xs text-text-secondary">
            <StackGlyph />
            {profile.modsEnabled} mod{profile.modsEnabled === 1 ? '' : 's'} enabled
          </div>

          {/* Play affordance on hover */}
          <div className="mt-3 flex items-center gap-1.5 text-sm font-semibold text-accent-bright opacity-0 -translate-x-1 group-hover:opacity-100 group-hover:translate-x-0 transition-all">
            <PlayGlyph /> Enter pack
          </div>
        </div>
      </button>

      {canDelete && (
        <button
          onClick={onDelete}
          className="absolute top-3 right-3 opacity-0 group-hover:opacity-100 transition-opacity p-1.5 rounded-lg bg-surface-0/70 border border-border text-text-muted hover:text-danger hover:border-danger/40"
          title="Delete pack"
        >
          <TrashIcon />
        </button>
      )}
    </div>
  )
}

function useBackground(id: string, has: boolean): string {
  const [url, setUrl] = useState('')
  useEffect(() => {
    let alive = true
    if (!has) {
      setUrl('')
      return
    }
    backend.getProfileBackground(id).then(u => { if (alive) setUrl(u) }).catch(() => {})
    return () => { alive = false }
  }, [id, has])
  return url
}

function PlusIcon() {
  return (
    <svg width="14" height="14" viewBox="0 0 14 14" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round">
      <line x1="7" y1="2.5" x2="7" y2="11.5" />
      <line x1="2.5" y1="7" x2="11.5" y2="7" />
    </svg>
  )
}

function ImportIcon() {
  return (
    <svg width="14" height="14" viewBox="0 0 14 14" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round">
      <path d="M7 1.5v7" />
      <polyline points="4,6 7,9 10,6" />
      <path d="M2 11.5h10" />
    </svg>
  )
}

function PlayGlyph() {
  return (
    <svg width="12" height="12" viewBox="0 0 12 12" fill="currentColor">
      <path d="M3 2.2v7.6a.4.4 0 0 0 .61.34l6-3.8a.4.4 0 0 0 0-.68l-6-3.8A.4.4 0 0 0 3 2.2Z" />
    </svg>
  )
}

function StackGlyph() {
  return (
    <svg width="12" height="12" viewBox="0 0 14 14" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round">
      <path d="M7 1.5 12.5 4 7 6.5 1.5 4 7 1.5Z" />
      <path d="M1.5 7 7 9.5 12.5 7" />
      <path d="M1.5 10 7 12.5 12.5 10" />
    </svg>
  )
}

function MountainGlyph() {
  return (
    <svg width="72" height="72" viewBox="0 0 48 48" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinejoin="round">
      <path d="M4 38 18 14l8 12 4-6 10 18H4Z" />
      <path d="M18 14l4 6" />
    </svg>
  )
}

function TrashIcon() {
  return (
    <svg width="13" height="13" viewBox="0 0 12 12" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round">
      <polyline points="1,3 11,3" />
      <path d="M4.5 3V2h3v1" />
      <path d="M2 3l.8 7.5h6.4L10 3" />
    </svg>
  )
}
