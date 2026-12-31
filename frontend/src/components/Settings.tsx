import { useEffect, useState } from 'react'
import * as backend from '../lib/backend'
import type { AppConfig, NexusStatus, NxmHandlerStatus } from '../types'

interface Props {
  onClose: () => void
  onSaved?: () => void
}

export function Settings({ onClose, onSaved }: Props) {
  const [config, setConfig] = useState<AppConfig>({
    gamePath: '',
    modsDir: '',
    skseExe: '',
    profilesDir: '',
    vfsLogFull: false,
    nexusApiKey: '',
  })
  const [saving, setSaving] = useState(false)
  const [saved, setSaved] = useState(false)
  const [detecting, setDetecting] = useState(false)
  const [detectMsg, setDetectMsg] = useState<string | null>(null)

  const [instancePath, setInstancePath] = useState('')
  const [moving, setMoving] = useState(false)
  const [moveMsg, setMoveMsg] = useState<string | null>(null)

  const [nexus, setNexus] = useState<NexusStatus | null>(null)
  const [nexusBusy, setNexusBusy] = useState<'verify' | 'check' | 'backfill' | null>(null)
  const [nexusMsg, setNexusMsg] = useState<string | null>(null)
  const [handlerOk, setHandlerOk] = useState<boolean | null>(null)
  const [handlerStatus, setHandlerStatus] = useState<NxmHandlerStatus | null>(null)

  useEffect(() => {
    backend.getConfig().then(setConfig).catch(() => {})
    backend.getInstancePath().then(setInstancePath).catch(() => {})
    refreshHandlerStatus()
  }, [])

  async function verifyNexus() {
    setNexusBusy('verify')
    setNexusMsg(null)
    try {
      // Save first so the backend validates the key currently in the box.
      await backend.saveConfig(config)
      const st = await backend.validateNexusKey()
      setNexus(st)
    } catch (e) {
      setNexusMsg(String(e))
    } finally {
      setNexusBusy(null)
    }
  }

  async function checkUpdates() {
    setNexusBusy('check')
    setNexusMsg(null)
    try {
      await backend.saveConfig(config)
      const n = await backend.checkUpdates()
      setNexusMsg(n > 0 ? `${n} update${n !== 1 ? 's' : ''} available — see the "update" tags in the mod list.` : 'All mods are up to date.')
      onSaved?.()
    } catch (e) {
      setNexusMsg(String(e))
    } finally {
      setNexusBusy(null)
    }
  }

  async function backfill() {
    setNexusBusy('backfill')
    setNexusMsg(null)
    try {
      await backend.saveConfig(config)
      const n = await backend.backfillMetadata()
      setNexusMsg(n > 0 ? `Linked ${n} existing mod${n !== 1 ? 's' : ''} to Nexus for update tracking.` : 'No additional mods could be matched on Nexus.')
      onSaved?.()
    } catch (e) {
      setNexusMsg(String(e))
    } finally {
      setNexusBusy(null)
    }
  }

  async function registerHandler() {
    try {
      await backend.registerNxmHandler()
      await refreshHandlerStatus()
    } catch {
      setHandlerOk(false)
    }
  }

  async function refreshHandlerStatus() {
    try {
      const st = await backend.nxmHandlerStatus()
      setHandlerStatus(st)
      setHandlerOk(st.registered)
    } catch {
      setHandlerStatus(null)
      setHandlerOk(false)
    }
  }

  const [packBusy, setPackBusy] = useState<'export' | 'import' | null>(null)
  const [packMsg, setPackMsg] = useState<string | null>(null)

  async function exportPack() {
    setPackBusy('export')
    setPackMsg(null)
    try {
      const dest = await backend.exportPack()
      setPackMsg(dest ? `Exported to ${dest}` : null)
    } catch (e) {
      setPackMsg(`Export failed: ${e}`)
    } finally {
      setPackBusy(null)
    }
  }

  async function importPack() {
    if (!window.confirm(
      'Import a modpack?\n\n' +
      'This rebuilds the entire setup — mods, load order, INIs, ENB/SKSE, and tool output — into your instance and switches to it. No Nexus account or downloads needed.\n\n' +
      'Requirement: Skyrim Special Edition must already be installed on this PC (the pack carries the mods, not the base game).',
    )) {
      return
    }
    setPackBusy('import')
    setPackMsg(null)
    try {
      const name = await backend.importPack()
      if (name) {
        setPackMsg(`Imported "${name}" and switched to it.`)
        onSaved?.()
      }
    } catch (e) {
      setPackMsg(`Import failed: ${e}`)
    } finally {
      setPackBusy(null)
    }
  }

  async function handleDetect() {
    setDetecting(true)
    setDetectMsg(null)
    try {
      const path = await backend.detectGamePath()
      if (path) {
        setConfig(c => ({ ...c, gamePath: path }))
        setDetectMsg('Found — click Save to apply.')
      } else {
        setDetectMsg("Couldn't find Skyrim SE automatically. Enter the path manually.")
      }
    } catch {
      setDetectMsg('Detection failed.')
    } finally {
      setDetecting(false)
    }
  }

  async function handleSave() {
    setSaving(true)
    try {
      await backend.saveConfig(config)
      // Pull back the (possibly auto-detected) SKSE path the backend resolved.
      backend.getConfig().then(setConfig).catch(() => {})
      setSaved(true)
      onSaved?.()
      setTimeout(() => setSaved(false), 2000)
    } finally {
      setSaving(false)
    }
  }

  async function moveInstance() {
    if (!window.confirm(
      'Move your whole instance — mods, profiles, INIs, overwrite, and version history — to another folder?\n\n' +
      'Pick an empty folder (ideally on the drive you want, e.g. E:\\Immersive Rim\\Modlist). Everything is copied there and the app switches to it.\n\n' +
      'Your original folder is left in place — delete it once you\'ve confirmed everything works.',
    )) {
      return
    }
    setMoving(true)
    setMoveMsg(null)
    try {
      const dest = await backend.moveInstance()
      if (dest) {
        setInstancePath(dest)
        setMoveMsg('Moved — now running from the new folder. The old one can be deleted once you\'ve verified your setup.')
        backend.getConfig().then(setConfig).catch(() => {})
        onSaved?.()
      }
    } catch (e) {
      setMoveMsg(`Move failed: ${e}`)
    } finally {
      setMoving(false)
    }
  }

  return (
    <div className="fixed inset-0 bg-black/60 flex items-center justify-center z-50 p-6" onClick={onClose}>
      <div
        className="bg-surface-1 border border-border rounded-lg w-[520px] max-h-full flex flex-col shadow-2xl"
        onClick={e => e.stopPropagation()}
      >
        <div className="flex items-center justify-between px-5 py-4 border-b border-border shrink-0">
          <h2 className="text-base font-semibold text-text-primary">Settings</h2>
          <button
            onClick={onClose}
            className="text-text-muted hover:text-text-primary transition-colors"
          >
            <CloseIcon />
          </button>
        </div>

        <div className="flex-1 overflow-y-auto px-5 py-4 space-y-6">
          {/* Paths */}
          <Section title="Paths">
            <Field
              label="Skyrim SE Game Path"
              value={config.gamePath}
              onChange={v => setConfig(c => ({ ...c, gamePath: v }))}
              placeholder="C:\Program Files (x86)\Steam\steamapps\common\Skyrim Special Edition"
              action={
                <button
                  onClick={handleDetect}
                  disabled={detecting}
                  className="shrink-0 px-2.5 py-1.5 text-xs font-medium border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors disabled:opacity-50 flex items-center gap-1.5"
                  title="Find Skyrim SE via your Steam libraries"
                >
                  {detecting && <Spinner />}
                  Auto-detect
                </button>
              }
              hint={detectMsg ?? undefined}
            />
            <Field
              label="Instance Folder (mods, profiles, INIs, history — MO2-compatible)"
              value={instancePath}
              onChange={() => {}}
              placeholder=""
              readOnly
              action={
                <button
                  onClick={moveInstance}
                  disabled={moving}
                  className="shrink-0 px-2.5 py-1.5 text-xs font-medium border border-accent/60 rounded text-accent hover:bg-accent/10 transition-colors disabled:opacity-50 flex items-center gap-1.5"
                  title="Copy the whole instance to another folder/drive and switch to it"
                >
                  {moving && <Spinner />}
                  Move…
                </button>
              }
              hint={
                moveMsg ??
                'Everything lives in one portable folder. Click Move to relocate it to another drive — it copies, then switches.'
              }
            />
            <p className="text-xs text-text-muted">
              SKSE and ENB are installed from the <span className="text-text-secondary">Tools</span> menu, not here.
            </p>
          </Section>

          {/* Nexus Mods integration */}
          <Section
            title="Nexus Mods"
            action={
              <button
                onClick={() => backend.openURL('https://www.nexusmods.com/users/myaccount?tab=api')}
                className="text-xs text-accent hover:underline"
              >
                Get an API key
              </button>
            }
          >
            <Field
              label="Personal API Key"
              value={config.nexusApiKey}
              onChange={v => setConfig(c => ({ ...c, nexusApiKey: v }))}
              placeholder="Paste your key from nexusmods.com → account → API"
              action={
                <button
                  onClick={verifyNexus}
                  disabled={nexusBusy !== null}
                  className="shrink-0 px-2.5 py-1.5 text-xs font-medium border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors disabled:opacity-50 flex items-center gap-1.5"
                >
                  {nexusBusy === 'verify' && <Spinner />}
                  Verify
                </button>
              }
              hint={
                nexus
                  ? nexus.valid
                    ? `Signed in as ${nexus.userName}${nexus.isPremium ? ' (Premium)' : ''}.`
                    : nexus.error ?? 'Key not valid.'
                  : 'Enables one-click installs and update checking.'
              }
            />

            <div className="flex items-center justify-between text-xs">
              <span className="text-text-secondary">
                "Mod Manager Download" handler:{' '}
                <span className={handlerOk ? 'text-success' : 'text-warning'}>
                  {handlerOk == null ? '…' : handlerOk ? 'registered' : 'not registered'}
                </span>
              </span>
              {!handlerOk && (
                <button onClick={registerHandler} className="text-accent hover:underline">
                  Register
                </button>
              )}
            </div>
            {/* Diagnostics only matter when the handler isn't working — keep the
                happy path uncluttered. */}
            {(!handlerOk || handlerStatus?.error) && (
              <div className="space-y-1">
                {handlerStatus?.command && (
                  <p className="text-[11px] text-text-muted font-mono break-all">{handlerStatus.command}</p>
                )}
                {handlerStatus?.forwardAddress && (
                  <p className="text-[11px] text-text-muted font-mono break-all">forward: {handlerStatus.forwardAddress}</p>
                )}
                {handlerStatus?.logPath && (
                  <p className="text-[11px] text-text-muted font-mono break-all">log: {handlerStatus.logPath}</p>
                )}
                {handlerStatus?.error && (
                  <p className="text-xs text-warning break-all">{handlerStatus.error}</p>
                )}
              </div>
            )}

            <div className="flex items-center gap-2">
              <button
                onClick={checkUpdates}
                disabled={nexusBusy !== null}
                className="flex-1 px-3 py-1.5 text-xs font-medium border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors disabled:opacity-50 flex items-center justify-center gap-1.5"
              >
                {nexusBusy === 'check' && <Spinner />}
                Check for Updates
              </button>
              <button
                onClick={backfill}
                disabled={nexusBusy !== null}
                title="Match already-installed mods to Nexus by file hash so they can be update-checked"
                className="flex-1 px-3 py-1.5 text-xs font-medium border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors disabled:opacity-50 flex items-center justify-center gap-1.5"
              >
                {nexusBusy === 'backfill' && <Spinner />}
                Link Existing Mods
              </button>
            </div>
            {nexusMsg && <p className="text-xs text-text-muted">{nexusMsg}</p>}
          </Section>

          {/* Modpack export / import */}
          <Section title="Modpack">
            <p className="text-xs text-text-muted">
              Bundle this pack — every mod file, load order, INIs, ENB/SKSE, and tool output — into one
              self-contained <span className="font-mono">.smlpack</span>. Hand it to anyone: they import and play, no
              Nexus account or downloads. They just need Skyrim SE installed.
            </p>
            <div className="flex items-center gap-2">
              <button
                onClick={exportPack}
                disabled={packBusy !== null}
                className="flex-1 px-3 py-1.5 text-xs font-medium border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors disabled:opacity-50 flex items-center justify-center gap-1.5"
              >
                {packBusy === 'export' && <Spinner />}
                Export Pack…
              </button>
              <button
                onClick={importPack}
                disabled={packBusy !== null}
                className="flex-1 px-3 py-1.5 text-xs font-medium border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors disabled:opacity-50 flex items-center justify-center gap-1.5"
              >
                {packBusy === 'import' && <Spinner />}
                Import Pack…
              </button>
            </div>
            {packMsg && <p className="text-xs text-text-muted break-all">{packMsg}</p>}
          </Section>
        </div>

        <div className="flex items-center justify-end gap-3 px-5 py-4 border-t border-border shrink-0">
          <button
            onClick={onClose}
            className="px-4 py-1.5 text-sm text-text-secondary hover:text-text-primary transition-colors"
          >
            Cancel
          </button>
          <button
            onClick={handleSave}
            disabled={saving}
            className="px-4 py-1.5 text-sm font-medium bg-accent text-white rounded hover:bg-accent-bright transition-colors disabled:opacity-50 flex items-center gap-2"
          >
            {saved ? 'Saved!' : saving ? 'Saving…' : 'Save'}
          </button>
        </div>
      </div>
    </div>
  )
}

function Section({
  title,
  action,
  children,
}: {
  title: string
  action?: React.ReactNode
  children: React.ReactNode
}) {
  return (
    <section className="space-y-3">
      <div className="flex items-center justify-between">
        <h3 className="text-xs font-semibold text-text-secondary uppercase tracking-wider">{title}</h3>
        {action}
      </div>
      {children}
    </section>
  )
}

function Field({
  label,
  value,
  onChange,
  placeholder,
  readOnly = false,
  action,
  hint,
}: {
  label: string
  value: string
  onChange: (v: string) => void
  placeholder: string
  readOnly?: boolean
  action?: React.ReactNode
  hint?: string
}) {
  return (
    <div className="space-y-1">
      <label className="text-xs font-medium text-text-secondary">{label}</label>
      <div className="flex items-center gap-2">
        <input
          type="text"
          value={value}
          onChange={e => onChange(e.target.value)}
          placeholder={placeholder}
          readOnly={readOnly}
          className={[
            'flex-1 min-w-0 bg-surface-0 border border-border rounded px-3 py-1.5 text-sm text-text-primary placeholder:text-text-muted focus:outline-none font-mono',
            readOnly ? 'opacity-60 cursor-default' : 'focus:border-accent',
          ].join(' ')}
        />
        {action}
      </div>
      {hint && <p className="text-xs text-text-muted">{hint}</p>}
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
