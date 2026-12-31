import { useRef } from 'react'

interface Props {
  value: string
  onChange: (v: string) => void
  placeholder?: string
}

// Shared metrics so the highlight layer and the textarea line up exactly.
const TEXT = 'font-mono text-xs leading-relaxed px-4 py-3 whitespace-pre'

// IniEditor is a lightweight syntax-highlighted editor: a transparent <textarea>
// (which keeps real caret/selection/undo) sits over a colored <pre> mirror. No
// editor dependency — INI is simple enough to tokenize inline.
export function IniEditor({ value, onChange, placeholder }: Props) {
  const preRef = useRef<HTMLPreElement>(null)

  // Keep the highlight layer scrolled in lockstep with the textarea.
  const syncScroll = (e: React.UIEvent<HTMLTextAreaElement>) => {
    const ta = e.currentTarget
    if (preRef.current) {
      preRef.current.scrollTop = ta.scrollTop
      preRef.current.scrollLeft = ta.scrollLeft
    }
  }

  const lines = value.split('\n')

  return (
    <div className="relative flex-1 min-h-0 overflow-hidden bg-surface-0">
      <pre
        ref={preRef}
        aria-hidden
        className={`absolute inset-0 m-0 overflow-hidden pointer-events-none text-text-primary ${TEXT}`}
      >
        {lines.map((line, i) => (
          <div key={i} className="min-h-[1.625em]">
            {line === '' ? ' ' : highlightLine(line)}
          </div>
        ))}
      </pre>
      <textarea
        spellCheck={false}
        wrap="off"
        value={value}
        onChange={e => onChange(e.target.value)}
        onScroll={syncScroll}
        placeholder={placeholder}
        className={`absolute inset-0 w-full h-full bg-transparent text-transparent caret-white resize-none overflow-auto focus:outline-none placeholder:text-text-muted ${TEXT}`}
      />
    </div>
  )
}

function highlightLine(line: string) {
  const trimmed = line.trimStart()

  if (trimmed.startsWith(';') || trimmed.startsWith('#')) {
    return <span className="text-text-muted italic">{line}</span>
  }
  if (trimmed.startsWith('[')) {
    return <span className="text-accent-bright font-semibold">{line}</span>
  }

  const eq = line.indexOf('=')
  if (eq >= 0) {
    const key = line.slice(0, eq)
    const val = line.slice(eq + 1)
    const numeric = /^-?\d+(\.\d+)?$/.test(val.trim())
    return (
      <>
        <span className="text-sky-300 light:text-sky-700">{key}</span>
        <span className="text-text-muted">=</span>
        <span className={numeric ? 'text-amber-300 light:text-amber-700' : 'text-emerald-300 light:text-emerald-700'}>{val}</span>
      </>
    )
  }

  return <span>{line}</span>
}
