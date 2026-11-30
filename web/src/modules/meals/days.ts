// Days and weeks in the household time zone. A menu day is a local day
// (YYYY-MM-DD) that the server keeps at 12:00 local in UTC. Local copy of the
// generic helpers of chores/days.ts (modules never import each other).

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

/** A real calendar day written as YYYY-MM-DD. */
export function isDay(day: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(day)) return false
  const [y, m, d] = splitDay(day)
  return new Date(Date.UTC(y, m - 1, d)).toISOString().slice(0, 10) === day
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

/** Calendar arithmetic on a local day (no zone involved). */
export function addDays(day: string, n: number): string {
  const [y, m, d] = splitDay(day)
  return new Date(Date.UTC(y, m - 1, d + n)).toISOString().slice(0, 10)
}

/** Whole days from `from` to `to` (both YYYY-MM-DD). */
export function daysBetween(from: string, to: string): number {
  const [a, b, c] = splitDay(from)
  const [x, y, z] = splitDay(to)
  return Math.round((Date.UTC(x, y - 1, z) - Date.UTC(a, b - 1, c)) / 86_400_000)
}

/** Monday of the week (Monday to Sunday, D7) that contains `day`. */
export function weekStart(day: string): string {
  const [y, m, d] = splitDay(day)
  const weekday = new Date(Date.UTC(y, m - 1, d)).getUTCDay() // 0 = Sunday
  return addDays(day, -((weekday + 6) % 7))
}

/** The 7 days of the week starting on `monday`. */
export function weekDays(monday: string): string[] {
  return Array.from({ length: 7 }, (_, i) => addDays(monday, i))
}

/** UTC bounds [start, end) of a local week, for the records filter. */
export function weekRange(monday: string, timeZone: string): { start: string; end: string } {
  const [y, m, d] = splitDay(monday)
  const [ny, nm, nd] = splitDay(addDays(monday, 7))
  return { start: pbDate(zonedToUtc(y, m, d, 0, timeZone)), end: pbDate(zonedToUtc(ny, nm, nd, 0, timeZone)) }
}

const fmt = (options: Intl.DateTimeFormatOptions) => new Intl.DateTimeFormat('es-ES', { ...options, timeZone: 'UTC' })
const atNoon = (day: string) => {
  const [y, m, d] = splitDay(day)
  return new Date(Date.UTC(y, m - 1, d, 12))
}

/** "miércoles, 2 de diciembre". */
export function dayLabel(day: string): string {
  return fmt({ weekday: 'long', day: 'numeric', month: 'long' }).format(atNoon(day))
}

/** "miércoles". */
export function weekdayName(day: string): string {
  return fmt({ weekday: 'long' }).format(atNoon(day))
}

const shortDay = (day: string) => fmt({ day: 'numeric', month: 'short' }).format(atNoon(day)).replace('.', '')

/** "30 nov – 6 dic". */
export function weekLabel(monday: string): string {
  return `${shortDay(monday)} – ${shortDay(addDays(monday, 6))}`
}
