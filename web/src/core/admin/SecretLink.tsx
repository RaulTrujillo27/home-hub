import { useId, useMemo, useRef, useState } from 'react'
import { encode } from 'uqr'
import { Button } from '../../ui/Button'

/**
 * Read-only, copyable field for a one-time link. The value lives only in the
 * parent's mutation state: never stored, logged or put in the URL.
 */
export function SecretLink({ label, value }: { label: string; value: string }) {
  const id = useId()
  const input = useRef<HTMLInputElement>(null)
  const [copied, setCopied] = useState(false)

  async function copy() {
    try {
      await navigator.clipboard.writeText(value)
      setCopied(true)
    } catch {
      // Clipboard unavailable (permissions, old browser): select it for a manual copy.
      input.current?.select()
    }
  }

  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={id} className="font-medium">{label}</label>
      <div className="flex gap-2">
        <input
          ref={input}
          id={id}
          readOnly
          value={value}
          onFocus={(e) => e.target.select()}
          autoComplete="off"
          spellCheck={false}
          className="min-h-11 min-w-0 flex-1 rounded-xl border border-slate-300 bg-white px-3 text-base text-slate-900"
        />
        <Button variant="secondary" onClick={() => void copy()} className="px-4">Copiar</Button>
      </div>
      <p role="status" className="min-h-5 text-sm text-slate-700">{copied ? 'Copiado.' : ''}</p>
    </div>
  )
}

/** QR generated locally (uqr): the link never leaves the device to draw it. */
export function QrCode({ value, label }: { value: string; label: string }) {
  const { size, path } = useMemo(() => {
    const qr = encode(value, { ecc: 'M', border: 2 })
    let d = ''
    qr.data.forEach((row, y) => row.forEach((dark, x) => { if (dark) d += `M${x} ${y}h1v1h-1z` }))
    return { size: qr.size, path: d }
  }, [value])
  return (
    <svg role="img" aria-label={label} viewBox={`0 0 ${size} ${size}`} shapeRendering="crispEdges" className="size-56 self-center rounded-lg bg-white">
      <rect width={size} height={size} fill="#fff" />
      <path d={path} fill="#000" />
    </svg>
  )
}
