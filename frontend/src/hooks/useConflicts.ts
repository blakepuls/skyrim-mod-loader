import { useCallback, useEffect, useState } from 'react'
import * as backend from '../lib/backend'
import type { ConflictFile } from '../types'

export function useConflicts(selectedModId: string | null) {
  const [conflicts, setConflicts] = useState<ConflictFile[]>([])
  const [loading, setLoading] = useState(false)

  const load = useCallback(async (modId: string) => {
    setLoading(true)
    try {
      const result = await backend.getConflictsForMod(modId)
      setConflicts(result)
    } catch {
      setConflicts([])
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    if (selectedModId) {
      load(selectedModId)
    } else {
      setConflicts([])
    }
  }, [selectedModId, load])

  return { conflicts, loading }
}
