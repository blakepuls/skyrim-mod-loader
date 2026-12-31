import { useCallback, useEffect, useState } from 'react'
import * as backend from '../lib/backend'
import type { RootFileEntry, RootMod } from '../types'

export function useRootMods() {
  const [rootMods, setRootMods] = useState<RootMod[]>([])
  const [scan, setScan] = useState<RootFileEntry[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const refresh = useCallback(async () => {
    setLoading(true)
    try {
      const [mods, root] = await Promise.all([backend.getRootMods(), backend.scanGameRoot()])
      setRootMods(mods)
      setScan(root)
      setError(null)
    } catch (e) {
      setError(String(e))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    refresh()
  }, [refresh])

  const setEnabled = useCallback(
    async (id: string, enabled: boolean) => {
      setBusy(true)
      // Optimistic toggle so the switch feels instant; refresh reconciles.
      setRootMods(cur => cur.map(m => (m.id === id ? { ...m, enabled } : m)))
      try {
        await backend.setRootModEnabled(id, enabled)
        await refresh()
      } catch (e) {
        setError(String(e))
        await refresh()
      } finally {
        setBusy(false)
      }
    },
    [refresh],
  )

  const restoreVanilla = useCallback(async () => {
    setBusy(true)
    try {
      await backend.restoreVanillaRoot()
      // Deployment is undone but enable flags persist; reflect by clearing them
      // visually until the next launch/toggle re-deploys.
      await refresh()
    } catch (e) {
      setError(String(e))
    } finally {
      setBusy(false)
    }
  }, [refresh])

  return { rootMods, scan, loading, error, busy, refresh, setEnabled, restoreVanilla }
}
