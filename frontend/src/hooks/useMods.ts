import { useCallback, useEffect, useState } from 'react'
import * as backend from '../lib/backend'
import type { Mod } from '../types'

export function useMods() {
  const [mods, setMods] = useState<Mod[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  const refresh = useCallback(async () => {
    try {
      setLoading(true)
      const result = await backend.getMods()
      setMods(result)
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

  const setEnabled = useCallback(async (id: string, enabled: boolean) => {
    // Optimistic update
    setMods(prev => prev.map(m => m.id === id ? { ...m, enabled } : m))
    try {
      await backend.setModEnabled(id, enabled)
      await refresh() // pull recomputed conflict counts
    } catch {
      // Revert on failure
      await refresh()
    }
  }, [refresh])

  const reorder = useCallback(async (newOrder: Mod[]) => {
    const withPriority = newOrder.map((m, i) => ({ ...m, priority: i }))
    setMods(withPriority)
    try {
      await backend.reorderMods(withPriority.map(m => m.id))
      await refresh() // pull recomputed conflict counts
    } catch {
      await refresh()
    }
  }, [refresh])

  const remove = useCallback(async (id: string) => {
    // Optimistic removal; refresh reconciles on success or failure.
    setMods(prev => prev.filter(m => m.id !== id))
    try {
      await backend.deleteMod(id)
    } finally {
      await refresh()
    }
  }, [refresh])

  const scan = useCallback(async () => {
    setLoading(true)
    try {
      await backend.scanMods()
      setError(null)
    } catch (e) {
      setError(String(e))
    }
    await refresh()
  }, [refresh])

  return { mods, loading, error, refresh, setEnabled, reorder, scan, remove }
}
