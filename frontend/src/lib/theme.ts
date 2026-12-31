import { useSyncExternalStore } from 'react'

export type Theme = 'dark' | 'light'

const KEY = 'sml.theme'
const listeners = new Set<() => void>()

let theme: Theme = localStorage.getItem(KEY) === 'light' ? 'light' : 'dark'
document.documentElement.dataset.theme = theme

function setTheme(next: Theme) {
  theme = next
  document.documentElement.dataset.theme = next
  localStorage.setItem(KEY, next)
  listeners.forEach(notify => notify())
}

function subscribe(notify: () => void) {
  listeners.add(notify)
  return () => { listeners.delete(notify) }
}

/** The current theme, and a function that switches to the other one. */
export function useTheme(): [Theme, () => void] {
  const current = useSyncExternalStore(subscribe, () => theme)
  return [current, () => setTheme(current === 'dark' ? 'light' : 'dark')]
}
