const DARK = '#0F172A'
const LIGHT = '#FFFFFF'

function luminance(hex: string): number | null {
  const m = /^#?([0-9a-f]{6})$/i.exec(hex.trim())
  if (!m) return null
  const n = parseInt(m[1]!, 16)
  const channel = (c: number) => {
    const s = c / 255
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4
  }
  return 0.2126 * channel((n >> 16) & 255) + 0.7152 * channel((n >> 8) & 255) + 0.0722 * channel(n & 255)
}

/** Text color (white or slate-900) with the higher WCAG contrast over `background`. */
export function readableTextColor(background: string): string {
  const l = luminance(background)
  if (l === null) return DARK
  const onLight = 1.05 / (l + 0.05)
  const onDark = (l + 0.05) / (luminance(DARK)! + 0.05)
  return onLight > onDark ? LIGHT : DARK
}

/** Up to two initials ("Ana María" → "AM"); "?" when there is no name. */
export function initials(name: string): string {
  const words = name.trim().split(/\s+/).filter(Boolean)
  if (!words.length) return '?'
  return words
    .slice(0, 2)
    .map((w) => w[0]!.toUpperCase())
    .join('')
}
