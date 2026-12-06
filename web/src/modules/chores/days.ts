// Days and months in the household time zone. A "vez" is a local day
// (YYYY-MM-DD) and the server sends it already as `day` in the agenda; here we
// only work out today, the history month bounds and labels. Local copy of the
// generic helpers of expenses/period.ts (modules never import each other).

/** "YYYY-MM" */
export type Month = string

function safeZone(timeZone: string): string {
  try {
    new Intl.DateTimeFormat('en-US', { timeZone })
    return timeZone
  } catch {
    return 'UTC'
  }
}

const partsFormatters = new Map<string, Intl.DateTimeFormat>()

/** Wall-clock fields of an instant in a zone. */
function wallClock(ms: number, timeZone: string) {
  const zone = safeZone(timeZone)
  let f = partsFormatters.get(zone)
  if (!f) {
    f = new Intl.DateTimeFormat('en-US', {
      timeZone: zone, hourCycle: 'h23', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit',
    })
    partsFormatters.set(zone, f)
  }
  const p: Record<string, number> = {}
  for (const part of f.formatToParts(new Date(ms))) if (part.type !== 'literal') p[part.type] = Number(part.value)
  return { y: p.year!, m: p.month!, d: p.day!, h: p.hour!, min: p.minute!, s: p.second! }
}

/** Zone offset (ms) at an instant. */
function offset(ms: number, timeZone: string): number {
  const w = wallClock(ms, timeZone)
  return Date.UTC(w.y, w.m - 1, w.d, w.h, w.min, w.s) - (ms - (((ms % 1000) + 1000) % 1000))
}

/** UTC instant of a local wall-clock time (checked twice for DST changes). */
function zonedToUtc(y: number, m: number, d: number, h: number, timeZone: string): number {
  const guess = Date.UTC(y, m - 1, d, h)
  const first = guess - offset(guess, timeZone)
  return guess - offset(first, timeZone)
}

/** PocketBase date text: "2026-11-28 11:00:00.000Z". */
const pbDate = (ms: number) => new Date(ms).toISOString().replace('T', ' ')

const pad = (n: number) => String(n).padStart(2, '0')

function splitDay(day: string): [number, number, number] {
  const [y, m, d] = day.split('-').map(Number) as [number, number, number]
  return [y, m, d]
}

/** Local day (YYYY-MM-DD) of a UTC date from the server; '' when invalid. */
export function localDay(utc: string, timeZone: string): string {
  const ms = utc ? new Date(utc.replace(' ', 'T')).getTime() : NaN
  if (Number.isNaN(ms)) return ''
  const w = wallClock(ms, timeZone)
  return `${w.y}-${pad(w.m)}-${pad(w.d)}`
}

/** Today in the household zone (YYYY-MM-DD). */
export function todayIn(timeZone: string, now = new Date()): string {
  return localDay(now.toISOString(), timeZone)
}

/** Current month in the household zone. */
export function currentMonth(timeZone: string, now = new Date()): Month {
  return todayIn(timeZone, now).slice(0, 7)
}

/** UTC bounds [start, end) of a local month, for the records filter. */
export function monthRange(month: Month, timeZone: string): { start: string; end: string } {
  const [y, m] = month.split('-').map(Number) as [number, number]
  const next = m === 12 ? [y + 1, 1] : [y, m + 1]
  return { start: pbDate(zonedToUtc(y, m, 1, 0, timeZone)), end: pbDate(zonedToUtc(next[0]!, next[1]!, 1, 0, timeZone)) }
}

/** Calendar arithmetic on a local day (no zone involved). */
export function addDays(day: string, n: number): string {
  const [y, m, d] = splitDay(day)
  return new Date(Date.UTC(y, m - 1, d + n)).toISOString().slice(0, 10)
}

/** Whole days from `from` to `to` (both YYYY-MM-DD). */
function daysBetween(from: string, to: string): number {
  const [a, b, c] = splitDay(from)
  const [x, y, z] = splitDay(to)
  return Math.round((Date.UTC(x, y - 1, z) - Date.UTC(a, b - 1, c)) / 86_400_000)
}

export function shiftMonth(month: Month, delta: number): Month {
  const [y, m] = month.split('-').map(Number) as [number, number]
  const index = y * 12 + (m - 1) + delta
  return `${Math.floor(index / 12)}-${pad((index % 12) + 1)}`
}

const fmt = (options: Intl.DateTimeFormatOptions) => new Intl.DateTimeFormat('es-ES', { ...options, timeZone: 'UTC' })
const atNoon = (day: string) => {
  const [y, m, d] = splitDay(day)
  return new Date(Date.UTC(y, m - 1, d, 12))
}

/** "diciembre de 2026". */
export function monthLabel(month: Month): string {
  const [y, m] = month.split('-').map(Number) as [number, number]
  return fmt({ month: 'long', year: 'numeric' }).format(new Date(Date.UTC(y, m - 1, 15)))
}

/** "diciembre". */
export function monthName(month: Month): string {
  const [y, m] = month.split('-').map(Number) as [number, number]
  return fmt({ month: 'long' }).format(new Date(Date.UTC(y, m - 1, 15)))
}

/** "miércoles, 2 de diciembre". */
export function dayLabel(day: string): string {
  return fmt({ weekday: 'long', day: 'numeric', month: 'long' }).format(atNoon(day))
}

/** "Hoy", "Mañana", "Ayer" or the full day. */
export function relativeDay(day: string, today: string): string {
  const diff = daysBetween(today, day)
  if (diff === 0) return 'Hoy'
  if (diff === 1) return 'Mañana'
  if (diff === -1) return 'Ayer'
  return dayLabel(day)
}

/** "Atrasada · desde ayer / el jueves / el 12 de noviembre". */
export function overdueLabel(day: string, today: string): string {
  const diff = daysBetween(day, today)
  if (diff === 1) return 'Atrasada · desde ayer'
  if (diff > 1 && diff < 7) return `Atrasada · desde el ${fmt({ weekday: 'long' }).format(atNoon(day))}`
  return `Atrasada · desde el ${fmt({ day: 'numeric', month: 'long' }).format(atNoon(day))}`
}

/**
 * A task done once (#173): "Una vez, sin fecha", "Una vez, hoy", "Una vez,
 * el miércoles, 2 de diciembre" or "Una vez · Atrasada · desde ayer".
 */
export function onceSummary(day: string, today: string): string {
  if (!day) return 'Una vez, sin fecha'
  if (day < today) return `Una vez · ${overdueLabel(day, today)}`
  const rel = relativeDay(day, today)
  return ['Hoy', 'Mañana'].includes(rel) ? `Una vez, ${rel.toLowerCase()}` : `Una vez, el ${rel}`
}
