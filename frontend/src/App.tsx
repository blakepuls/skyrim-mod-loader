import { useCallback, useEffect, useRef, useState } from 'react'
import { DevMode } from './components/DevMode'
import { FomodWizard } from './components/FomodWizard'
import { InstallProgressStack } from './components/InstallProgressCard'
import { Launcher } from './components/Launcher'
import { PlayerMode } from './components/PlayerMode'
import { useMods } from './hooks/useMods'
import { useVfsStatus } from './hooks/useVfsStatus'
import * as backend from './lib/backend'
import type { FomodConfig, InstallProgress, Profile, ViewMode } from './types'

type AppView = 'launcher' | ViewMode

type Toast = { id: number; kind: 'info' | 'error'; msg: string }

type WizardJob = { path: string; config: FomodConfig; reconfigureId?: string; initialSelection?: string[] }

export default function App() {
  const { mods, loading, error: modsError, setEnabled, reorder, refresh, scan, remove } = useMods()
  const { status, launching, closing, actionError, launch, closeGame } = useVfsStatus()

  const [profiles, setProfiles] = useState<Profile[]>([])
  const [profilesReady, setProfilesReady] = useState(false)
  const [view, setView] = useState<AppView>('launcher')
  const [rootFocusToken, setRootFocusToken] = useState(0)
  // True while the Game Root tab is showing, so file drops are routed straight
  // into the game folder instead of being guessed as Data mods.
  const rootDropActiveRef = useRef(false)

  const [toasts, setToasts] = useState<Toast[]>([])
  // FOMOD wizards are queued so two mods that both need the options wizard (e.g.
  // two one-click Nexus downloads finishing close together) prompt one after the
  // other instead of clobbering each other. `reconfigureId` set => the head job
  // is editing an installed mod in place (Reconfigure) rather than a fresh drop.
  const [wizardQueue, setWizardQueue] = useState<WizardJob[]>([])
  const wizard = wizardQueue[0] ?? null
  const enqueueWizard = (j: WizardJob) => setWizardQueue(q => [...q, j])
  const dequeueWizard = () => { setWizardQueue(q => q.slice(1)); setInstallError(null) }
  const [installError, setInstallError] = useState<string | null>(null)
  // All in-flight install/download jobs, condensed into one progress card.
  const [jobs, setJobs] = useState<InstallProgress[]>([])
  const toastSeq = useRef(0)

  const activeProfile = profiles.find(p => p.isActive) ?? null

  // Toasts stack: each install (multiple can finish in sequence) gets its own
  // message instead of clobbering the previous one. Each auto-dismisses on its
  // own timer; we keep only the most recent few so a batch install can't bury
  // the whole corner.
  const showToast = useCallback((kind: 'info' | 'error', msg: string) => {
    const id = ++toastSeq.current
    setToasts(prev => [...prev, { id, kind, msg }].slice(-5))
    window.setTimeout(() => setToasts(prev => prev.filter(t => t.id !== id)), 5000)
  }, [])

  const loadProfiles = useCallback(async () => {
    const list = await backend.getProfiles()
    setProfiles(list)
    return list
  }, [])

  useEffect(() => {
    let alive = true
    loadProfiles()
      .then(list => {
        if (!alive) return
        const active = list.find(p => p.isActive)
        setView(active ? normalizeMode(active.lastMode) : 'launcher')
      })
      .catch(e => {
        if (!alive) return
        showToast('error', `Could not load packs: ${e}`)
        setView('dev')
      })
      .finally(() => {
        if (alive) setProfilesReady(true)
      })
    return () => { alive = false }
  }, [loadProfiles, showToast])

  const persistMode = useCallback(async (mode: ViewMode) => {
    setView(mode)
    setProfiles(prev => prev.map(p => p.isActive ? { ...p, lastMode: mode } : p))
    try {
      await backend.setViewMode(mode)
    } catch (e) {
      showToast('error', `Could not remember mode: ${e}`)
    }
  }, [showToast])

  const openLauncher = useCallback(() => {
    setView('launcher')
    loadProfiles().catch(() => {})
  }, [loadProfiles])

  const enterProfile = useCallback(async (profile: Profile) => {
    try {
      if (!profile.isActive) {
        await backend.switchProfile(profile.id)
      }
      const list = await loadProfiles()
      const current = list.find(p => p.id === profile.id) ?? list.find(p => p.isActive) ?? profile
      await refresh()
      setView(normalizeMode(current.lastMode || profile.lastMode))
    } catch (e) {
      showToast('error', `Could not switch pack: ${e}`)
    }
  }, [loadProfiles, refresh, showToast])

  const handleBackgroundChanged = useCallback(() => {
    loadProfiles().catch(() => {})
  }, [loadProfiles])

  // Shared install pipeline for one archive/folder path. This is used by both
  // drag-and-drop and one-click Nexus downloads, regardless of the current view.
  const handleIncomingPath = useCallback(async (path: string, forceRoot = false) => {
    try {
      // Dropped (or picked) while the Game Root tab is open: the user is
      // explicitly managing the game folder, so skip the mod/root heuristic and
      // deploy straight into Game Root regardless of what the archive looks like.
      if (forceRoot) {
        const installed = await backend.installRootArchive(path)
        setRootFocusToken(k => k + 1)
        showToast('info', `Added "${installed}" to Game Root. Toggle it on there.`)
        return
      }
      // No "Working on…" toast here: the install-progress card already shows live
      // progress in the same corner, so a toast would just overlap it.
      const res = await backend.processDrop(path)
      if (res.kind === 'fomod' && res.fomod) {
        enqueueWizard({ path: res.path ?? path, config: res.fomod })
      } else if (res.kind === 'root') {
        const name = baseName(res.path ?? path)
        if (window.confirm(`"${name}" looks like a game-root mod (ENB / ReShade / preloader).\n\nAdd it to Game Root? It deploys into your game folder, next to SkyrimSE.exe - not into Data.`)) {
          const installed = await backend.installRootArchive(res.path ?? path)
          setRootFocusToken(k => k + 1)
          await persistMode('dev')
          showToast('info', `Added "${installed}" to Game Root. Toggle it on there.`)
        }
      } else {
        await refresh()
        await loadProfiles()
        showToast('info', `Installed "${res.modName}". Enable it in the list.`)
      }
    } catch (e) {
      showToast('error', `Install failed: ${e}`)
    }
  }, [loadProfiles, persistMode, refresh, showToast])

  // Handle files dropped onto the window (mod archives / folders).
  useEffect(() => {
    return backend.registerFileDrop(async paths => {
      const forceRoot = rootDropActiveRef.current
      for (const path of paths) {
        await handleIncomingPath(path, forceRoot)
      }
    })
  }, [handleIncomingPath])

  // Stream the active install/download job set into the bottom-right card.
  // Subscribe before consuming queued nxm:// links so cold-start browser clicks
  // are visible. The backend owns each job's lifecycle (incl. the brief "done").
  useEffect(() => {
    const off = backend.onInstallJobs(setJobs)
    backend.currentInstallJobs().then(setJobs).catch(() => {})
    return off
  }, [])

  // One-click Nexus install: a downloaded archive is ready, or a download failed.
  useEffect(() => {
    const offInstall = backend.onNxmInstall(path => { handleIncomingPath(path) })
    const offError = backend.onNxmError(msg => showToast('error', msg))
    backend.consumeStartupNxm().catch(() => {})
    return () => { offInstall(); offError() }
  }, [handleIncomingPath, showToast])

  async function handleFomodInstall(ids: string[]) {
    if (!wizard) return
    const { path, reconfigureId } = wizard
    dequeueWizard() // advance to the next queued wizard (if any) while this installs
    try {
      if (reconfigureId) {
        const label = mods.find(m => m.id === reconfigureId)?.name ?? reconfigureId
        await backend.applyReconfigure(reconfigureId, path, ids)
        await refresh()
        await loadProfiles()
        showToast('info', `Reconfigured "${label}".`)
      } else {
        const name = await backend.installFomodArchive(path, ids)
        await refresh()
        await loadProfiles()
        showToast('info', `Installed "${name}". Enable it in the list.`)
      }
    } catch (e) {
      showToast('error', `${reconfigureId ? 'Reconfigure' : 'Install'} failed: ${e}`)
    }
  }

  async function handleReconfigureMod(id: string) {
    const mod = mods.find(m => m.id === id)
    const label = mod?.name ?? id
    try {
      showToast('info', `Downloading "${label}" to reconfigure…`)
      const plan = await backend.beginReconfigure(id)
      enqueueWizard({ path: plan.archivePath, config: plan.fomod, reconfigureId: id, initialSelection: plan.currentSelection })
    } catch (e) {
      showToast('error', `Reconfigure failed: ${e}`)
    }
  }

  async function handleDeleteMod(id: string) {
    const mod = mods.find(m => m.id === id)
    const label = mod?.name ?? id
    if (!window.confirm(`Delete "${label}"?\n\nThis permanently removes the mod's files from your mods folder. Your other mods and load order are unaffected.`)) {
      return
    }
    try {
      await remove(id)
      await loadProfiles()
      showToast('info', `Deleted "${label}".`)
    } catch (e) {
      showToast('error', `Delete failed: ${e}`)
    }
  }

  async function handleUpdateMod(id: string) {
    const mod = mods.find(m => m.id === id)
    const label = mod?.name ?? id
    try {
      showToast('info', `Updating "${label}"...`)
      await backend.updateMod(id)
      await refresh()
      showToast('info', `Updated "${label}".`)
    } catch (e) {
      showToast('error', `Update failed: ${e}`)
      if (window.confirm("Couldn't auto-download this update. Free Nexus accounts must use the in-browser download button.\n\nOpen the mod page on Nexus?")) {
        backend.openModPage(id).catch(() => {})
      }
    }
  }

  async function handleReinstallMod(id: string) {
    const mod = mods.find(m => m.id === id)
    const label = mod?.name ?? id
    if (!window.confirm(`Reinstall "${label}" from Nexus?\n\nRe-downloads the exact version you have now and replaces its files in place (priority and load order are kept). Replays your FOMOD choices if any.`)) {
      return
    }
    try {
      showToast('info', `Reinstalling "${label}"...`)
      await backend.reinstallMod(id)
      await refresh()
      showToast('info', `Reinstalled "${label}".`)
    } catch (e) {
      showToast('error', `Reinstall failed: ${e}`)
      if (window.confirm("Couldn't auto-download this file. Free Nexus accounts must use the in-browser download button.\n\nOpen the mod page on Nexus?")) {
        backend.openModPage(id).catch(() => {})
      }
    }
  }

  return (
    <div className="relative h-full w-full overflow-hidden">
      {!profilesReady ? (
        <LoadingScreen />
      ) : view === 'launcher' ? (
        <Launcher profiles={profiles} onReload={async () => { await loadProfiles() }} onEnter={enterProfile} />
      ) : view === 'player' ? (
        <PlayerMode
          profile={activeProfile}
          mods={mods}
          status={status}
          launching={launching}
          closing={closing}
          actionError={actionError}
          onLaunch={launch}
          onCloseGame={closeGame}
          onDevMode={() => { persistMode('dev').catch(() => {}) }}
          onSwitchPack={openLauncher}
        />
      ) : (
        <DevMode
          mods={mods}
          loading={loading}
          modsError={modsError}
          setEnabled={setEnabled}
          reorder={reorder}
          scan={scan}
          refresh={refresh}
          onDeleteMod={handleDeleteMod}
          onUpdateMod={handleUpdateMod}
          onReinstallMod={handleReinstallMod}
          onReconfigureMod={handleReconfigureMod}
          onOpenModPage={(id) => backend.openModPage(id).catch(() => {})}
          status={status}
          launching={launching}
          closing={closing}
          actionError={actionError}
          onLaunch={launch}
          onCloseGame={closeGame}
          onPlayerMode={() => { persistMode('player').catch(() => {}) }}
          onSwitchPack={openLauncher}
          rootFocusToken={rootFocusToken}
          onRootViewChange={active => { rootDropActiveRef.current = active }}
          profile={activeProfile}
          onBackgroundChanged={handleBackgroundChanged}
        />
      )}

      {wizard && (
        <FomodWizard
          // key by path so switching to the next queued wizard remounts cleanly
          key={wizard.path}
          config={wizard.config}
          archivePath={wizard.path}
          installing={false}
          error={installError}
          initialSelectedIds={wizard.initialSelection}
          confirmLabel={wizard.reconfigureId ? 'Apply' : 'Install'}
          onCancel={() => {
            // Reconfigure staged a temp download; clean it up if abandoned.
            if (wizard.reconfigureId) backend.discardReconfigure(wizard.path).catch(() => {})
            dequeueWizard()
          }}
          onInstall={handleFomodInstall}
        />
      )}

      {(toasts.length > 0 || jobs.length > 0) && (
        <div className="fixed bottom-20 right-4 z-50 flex flex-col items-end gap-2">
          {toasts.map(t => (
            <div
              key={t.id}
              className={[
                'max-w-sm px-4 py-2.5 rounded border text-sm shadow-lg',
                t.kind === 'error'
                  ? 'bg-danger/15 border-danger/40 text-danger'
                  : 'bg-surface-2 border-border text-text-primary',
              ].join(' ')}
            >
              {t.msg}
            </div>
          ))}
          <InstallProgressStack jobs={jobs} />
        </div>
      )}
    </div>
  )
}

function normalizeMode(mode: string | undefined): ViewMode {
  return mode === 'dev' ? 'dev' : 'player'
}

function baseName(p: string): string {
  return p.replace(/\\/g, '/').split('/').pop() ?? p
}

function LoadingScreen() {
  return (
    <div className="h-full w-full bg-surface-0 text-text-primary flex items-center justify-center">
      <div className="flex items-center gap-3 text-sm text-text-secondary">
        <span className="w-2 h-2 rounded-full bg-accent animate-pulse" />
        Loading packs...
      </div>
    </div>
  )
}
