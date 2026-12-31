import { useEffect, useRef, useState } from 'react'
import type { InjectionLog } from '../types'
import * as backend from '../lib/backend'

interface Props {
  log: InjectionLog
}

/**
 * Live proof-of-injection panel: shows the hook DLL's status flags and a
 * scrolling feed of "[probe] <op> <hit|miss> <virtual> -> <real>" lines read
 * from %TEMP%\vfs-hook.log inside the game process. Hits are redirects into the
 * mod store; misses are the game falling through to vanilla BSAs.
 */
export function ActivityFeed({ log }: Props) {
  const feedRef = useRef<HTMLDivElement>(null)
  const [logFull, setLogFull] = useState(false)

  const redirects = log.recentRedirects ?? []

  useEffect(() => {
    backend.getConfig().then(c => setLogFull(c.vfsLogFull)).catch(() => {})
  }, [])

  async function toggleLogFull() {
    const next = !logFull
    setLogFull(next) // optimistic
    try {
      const cfg = await backend.getConfig()
      await backend.saveConfig({ ...cfg, vfsLogFull: next })
    } catch {
      setLogFull(!next) // revert on failure
    }
  }

  // Keep the feed pinned to the newest entries
  useEffect(() => {
    const el = feedRef.current
    if (el) el.scrollTop = el.scrollHeight
  }, [redirects.length])

  return (
    <div className="border-t border-border bg-surface-0 h-56 flex flex-col">
      {/* Status flags */}
      <div className="flex items-center gap-4 px-4 py-2 border-b border-border shrink-0 flex-wrap">
        <span className="text-xs font-medium text-text-secondary uppercase tracking-wider">
          VFS Activity
        </span>
        <Flag ok={log.attached && !log.detached} label={log.attached ? (log.detached ? 'Hook detached' : `Hook attached (PID ${log.pid})`) : 'Hook not attached'} />
        <Flag ok={log.mapLoaded} label={log.mapLoaded ? 'Map loaded' : 'Map not loaded'} />
        <Flag ok={log.hooksInstalled} label={log.hooksInstalled ? 'Hooks installed' : 'Hooks not installed'} />
        <button
          onClick={toggleLogFull}
          title="Full depth logs every file the game touches (loud; applies on next launch). Off shows only redirects and misses in modded folders."
          className={[
            'ml-auto flex items-center gap-1.5 text-xs px-2 py-0.5 rounded border transition-colors',
            logFull
              ? 'border-accent/50 text-accent bg-surface-2'
              : 'border-border text-text-muted hover:text-text-secondary',
          ].join(' ')}
        >
          <span className={`w-1.5 h-1.5 rounded-full ${logFull ? 'bg-accent' : 'bg-text-muted'}`} />
          {logFull ? 'Full depth' : 'Relevant only'}
        </button>
        <span className="text-xs text-text-primary font-mono">
          <span className={log.redirectCount > 0 ? 'text-success font-bold' : 'text-text-muted'}>
            {log.redirectCount.toLocaleString()}
          </span>
          <span className="text-text-muted"> redirects</span>
        </span>
      </div>

      {/* Redirect feed */}
      <div ref={feedRef} className="flex-1 overflow-y-auto px-4 py-1 font-mono text-xs leading-5">
        {!log.exists ? (
          <div className="text-text-muted py-4">
            No hook log yet — deploy the VFS and launch Skyrim to see live redirects.
          </div>
        ) : redirects.length === 0 ? (
          <div className="text-text-muted py-4">
            Hook is attached but no files have been redirected yet. Redirects appear
            here as the game opens modded files.
          </div>
        ) : (
          redirects.map((line, i) => <RedirectLine key={i} line={line} />)
        )}
      </div>

      {log.exists && (
        <div className="px-4 py-1 border-t border-border text-xs text-text-muted font-mono truncate shrink-0">
          {log.logPath}
        </div>
      )}
    </div>
  )
}

function RedirectLine({ line }: { line: string }) {
  // "[probe] create hit  textures\sky.dds -> C:\mods\foo\textures\sky.dds"
  // "[probe] qfull  miss meshes\clutter\barrel01.nif"
  // "[probe] dir-open redirect meshes\ -> C:\mods\foo\meshes"
  const m = line.match(/^\[probe\]\s+(\S+)\s+(hit|miss|redirect)\s+(.*?)(?:\s+->\s+(.*))?$/)
  if (!m) return <div className="text-text-muted truncate">{line}</div>
  const [, op, kind, virt, real] = m
  const isHit = kind !== 'miss'
  return (
    <div className="truncate" title={line}>
      <span className="text-text-muted">[{op}]</span>{' '}
      <span className={isHit ? 'text-text-primary' : 'text-text-muted'}>{virt}</span>
      {real && (
        <>
          {' '}
          <span className="text-success">→</span>{' '}
          <span className="text-text-secondary">{real}</span>
        </>
      )}
    </div>
  )
}

function Flag({ ok, label }: { ok: boolean; label: string }) {
  return (
    <span className="flex items-center gap-1.5 text-xs">
      <span className={`w-1.5 h-1.5 rounded-full ${ok ? 'bg-success' : 'bg-text-muted'}`} />
      <span className={ok ? 'text-text-secondary' : 'text-text-muted'}>{label}</span>
    </span>
  )
}
