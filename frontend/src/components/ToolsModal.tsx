import { EnbSeriesInstaller } from './EnbSeriesInstaller'
import { OverwritePanel } from './OverwritePanel'
import { SkseInstaller } from './SkseInstaller'
import { ToolManager } from './ToolManager'

interface Props {
  onClose: () => void
  onChanged?: () => void
}

export function ToolsModal({ onClose, onChanged }: Props) {
  return (
    <div className="fixed inset-0 bg-black/60 flex items-center justify-center z-50" onClick={onClose}>
      <div
        className="bg-surface-1 border border-border rounded-lg w-[560px] max-h-[85vh] flex flex-col shadow-2xl"
        onClick={e => e.stopPropagation()}
      >
        <div className="flex items-center justify-between px-5 py-4 border-b border-border shrink-0">
          <h2 className="text-base font-semibold text-text-primary">External Tools</h2>
          <button onClick={onClose} className="text-text-muted hover:text-text-primary transition-colors">
            <CloseIcon />
          </button>
        </div>

        <div className="px-5 py-4 space-y-4 overflow-y-auto">
          <ToolManager onChanged={onChanged} />

          <OverwritePanel onChanged={onChanged} />

          <div className="border-t border-border pt-4 space-y-4">
            <p className="text-xs text-text-muted">
              Script extender and graphics libraries installed into the game folder — not your Data folder.
            </p>
            <SkseInstaller onInstalled={onChanged} />
            <EnbSeriesInstaller onInstalled={onChanged} />
          </div>
        </div>

        <div className="flex items-center justify-end gap-3 px-5 py-4 border-t border-border">
          <button
            onClick={onClose}
            className="px-4 py-1.5 text-sm text-text-secondary hover:text-text-primary transition-colors"
          >
            Done
          </button>
        </div>
      </div>
    </div>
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
