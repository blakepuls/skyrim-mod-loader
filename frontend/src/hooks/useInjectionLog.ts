import { useEffect, useState } from 'react'
import * as backend from '../lib/backend'
import type { InjectionLog } from '../types'

const POLL_INTERVAL_MS = 1000

const EMPTY: InjectionLog = {
  logPath: '',
  exists: false,
  attached: false,
  pid: 0,
  processPath: '',
  mapLoaded: false,
  hooksInstalled: false,
  ready: false,
  detached: false,
  redirectCount: 0,
  recentRedirects: [],
}

/** Polls the hook DLL's log file while `enabled` is true. */
export function useInjectionLog(enabled: boolean) {
  const [log, setLog] = useState<InjectionLog>(EMPTY)

  useEffect(() => {
    if (!enabled) return
    let cancelled = false

    const poll = async () => {
      try {
        const result = await backend.getInjectionLog()
        if (!cancelled) setLog(result)
      } catch {
        // backend unavailable outside webview
      }
    }

    poll()
    const interval = setInterval(poll, POLL_INTERVAL_MS)
    return () => {
      cancelled = true
      clearInterval(interval)
    }
  }, [enabled])

  return log
}
