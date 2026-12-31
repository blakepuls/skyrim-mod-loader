import { useCallback, useEffect, useRef, useState } from 'react'
import * as backend from '../lib/backend'
import type { VfsStatus } from '../types'

const POLL_INTERVAL_MS = 2000

export function useVfsStatus() {
  const [status, setStatus] = useState<VfsStatus>({ state: 'stopped', injectedPids: [], injectionMode: 'inject', pluginStaged: false })
  const [deploying, setDeploying] = useState(false)
  const [launching, setLaunching] = useState(false)
  const [closing, setClosing] = useState(false)
  const [actionError, setActionError] = useState<string | null>(null)
  const intervalRef = useRef<ReturnType<typeof setInterval> | null>(null)

  const poll = useCallback(async () => {
    try {
      const s = await backend.getVfsStatus()
      setStatus(s)
    } catch {
      // Backend not reachable outside Wails webview — ignore
    }
  }, [])

  useEffect(() => {
    poll()
    intervalRef.current = setInterval(poll, POLL_INTERVAL_MS)
    return () => {
      if (intervalRef.current) clearInterval(intervalRef.current)
    }
  }, [poll])

  const deploy = useCallback(async () => {
    setDeploying(true)
    setActionError(null)
    try {
      await backend.deployVfs()
      await poll()
    } catch (e) {
      setActionError(String(e))
    } finally {
      setDeploying(false)
    }
  }, [poll])

  const stop = useCallback(async () => {
    setActionError(null)
    try {
      await backend.stopVfs()
      await poll()
    } catch (e) {
      setActionError(String(e))
    }
  }, [poll])

  const launch = useCallback(async () => {
    setLaunching(true)
    setActionError(null)
    try {
      await backend.launchSkyrim()
      await poll()
    } catch (e) {
      setActionError(String(e))
    } finally {
      setLaunching(false)
    }
  }, [poll])

  const closeGame = useCallback(async () => {
    setClosing(true)
    setActionError(null)
    try {
      await backend.closeGame()
      await poll()
    } catch (e) {
      setActionError(String(e))
    } finally {
      setClosing(false)
    }
  }, [poll])

  return { status, deploying, launching, closing, actionError, deploy, stop, launch, closeGame }
}
