import type { ConflictFile, Mod } from '../types'

interface Props {
  selectedMod: Mod | null
  conflicts: ConflictFile[]
  loading: boolean
  allMods: Mod[]
}

export function ConflictViewer({ selectedMod, conflicts, loading, allMods }: Props) {
  const modName = (id: string) => allMods.find(m => m.id === id)?.name ?? id

  if (!selectedMod) {
    return (
      <div className="flex flex-col h-full">
        <div className="flex items-center px-3 py-2 border-b border-border shrink-0">
          <span className="text-xs font-medium text-text-secondary uppercase tracking-wider">
            Conflicts
          </span>
        </div>
        <div className="flex-1 flex items-center justify-center text-text-muted text-sm">
          Select a mod to view conflicts
        </div>
      </div>
    )
  }

  // Split conflicts into "wins" (this mod is the winner) and "loses" (this mod is overridden)
  const wins = conflicts.filter(c => c.winnerMod === selectedMod.id)
  const loses = conflicts.filter(c => c.loserMods.includes(selectedMod.id))

  return (
    <div className="flex flex-col h-full">
      {/* Header */}
      <div className="flex items-center justify-between px-3 py-2 border-b border-border shrink-0">
        <span className="text-xs font-medium text-text-secondary uppercase tracking-wider">
          Conflicts
        </span>
        <span className="text-xs text-text-muted truncate ml-2 max-w-[60%] text-right" title={selectedMod.name}>
          {selectedMod.name}
        </span>
      </div>

      {loading ? (
        <div className="flex-1 flex items-center justify-center text-text-muted text-sm">
          Loading…
        </div>
      ) : conflicts.length === 0 ? (
        <div className="flex-1 flex items-center justify-center text-text-muted text-sm">
          No conflicts
        </div>
      ) : (
        <div className="flex-1 overflow-y-auto">
          {/* Wins section */}
          {wins.length > 0 && (
            <ConflictSection
              title="Overrides"
              subtitle={`${wins.length} file${wins.length !== 1 ? 's' : ''} where this mod wins`}
              titleColor="text-success"
            >
              {wins.map(c => (
                <ConflictRow
                  key={c.virtualPath}
                  path={c.virtualPath}
                  tag="WINS"
                  tagColor="text-success"
                  detail={`overrides: ${c.loserMods.map(modName).join(', ')}`}
                />
              ))}
            </ConflictSection>
          )}

          {/* Loses section */}
          {loses.length > 0 && (
            <ConflictSection
              title="Overridden"
              subtitle={`${loses.length} file${loses.length !== 1 ? 's' : ''} where this mod loses`}
              titleColor="text-warning"
            >
              {loses.map(c => (
                <ConflictRow
                  key={c.virtualPath}
                  path={c.virtualPath}
                  tag="LOSES"
                  tagColor="text-warning"
                  detail={`winner: ${modName(c.winnerMod)}`}
                />
              ))}
            </ConflictSection>
          )}
        </div>
      )}
    </div>
  )
}

function ConflictSection({
  title,
  subtitle,
  titleColor,
  children,
}: {
  title: string
  subtitle: string
  titleColor: string
  children: React.ReactNode
}) {
  return (
    <div className="border-b border-border last:border-0">
      <div className="px-3 py-2 bg-surface-2 sticky top-0">
        <span className={`text-xs font-semibold ${titleColor}`}>{title}</span>
        <span className="text-xs text-text-muted ml-2">{subtitle}</span>
      </div>
      <div className="divide-y divide-border/50">{children}</div>
    </div>
  )
}

function ConflictRow({
  path,
  tag,
  tagColor,
  detail,
}: {
  path: string
  tag: string
  tagColor: string
  detail: string
}) {
  const parts = path.split(/[/\\]/)
  const filename = parts[parts.length - 1]
  const dir = parts.slice(0, -1).join('\\')

  return (
    <div className="px-3 py-1.5 hover:bg-surface-2 transition-colors">
      <div className="flex items-center gap-2">
        <span className={`text-xs font-mono font-bold ${tagColor} shrink-0 w-10`}>{tag}</span>
        <span className="text-sm text-text-primary truncate">{filename}</span>
      </div>
      <div className="ml-12 text-xs text-text-muted truncate">{dir}</div>
      <div className="ml-12 text-xs text-text-secondary truncate italic">{detail}</div>
    </div>
  )
}
