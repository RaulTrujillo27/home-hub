// Days, times and months in the household time zone (never the browser's).
// The server expands repetitions and sends each occurrence with its local
// days; here we only work out today, the month grid, labels and the UTC
// instant of a local wall time typed in the editor. Local copy of the generic
// helpers of chores/days.ts (modules never import each other).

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

const pad = (n: number) => String(n).padStart(2, '0')

/** PocketBase date text: "2026-11-28 11:00:00.000Z". */
const pbDate = (ms: number) => new Date(ms).toISOString().replace('T', ' ')

const parseUtc = (utc: string) => (utc ? new Date(utc.replace(' ', 'T')).getTime() : NaN)

function splitDay(day: string): [number, number, number] {
  const [y, m, d] = day.split('-').map(Number) as [number, number, number]
  return [y, m, d]
}

/**
 * UTC instant (PocketBase text) of a local day and "HH:MM" in the zone, like
 * the server: a time skipped by the spring change moves forward by the jump
 * (02:30 → 03:30); a repeated one (autumn) is the first.
 */
export function zonedToUtc(day: string, time: string, timeZone: string): string {
  const [y, m, d] = splitDay(day)
  const [h, min] = (time || '').split(':').map(Number) as [number, number]
  const wall = Date.UTC(y, m - 1, d, h, min)
  if (Number.isNaN(wall)) return ''
  const before = wall - offset(wall - 86_400_000, timeZone)
  const after = wall - offset(wall + 86_400_000, timeZone)
  const matches = (ms: number) => {
    const w = wallClock(ms, timeZone)
    return Date.UTC(w.y, w.m - 1, w.d, w.h, w.min) === wall
  }
  const valid = [before, after].filter(matches)
  return pbDate(valid.length ? Math.min(...valid) : before)
}

/** Local day (YYYY-MM-DD) of a UTC date from the server; '' when invalid. */
export function localDay(utc: string, timeZone: string): string {
  const ms = parseUtc(utc)
  if (Number.isNaN(ms)) return ''
  const w = wallClock(ms, timeZone)
  return `${w.y}-${pad(w.m)}-${pad(w.d)}`
}

/** Local time ("HH:MM") of a UTC date from the server; '' when invalid. */
export function localTime(utc: string, timeZone: string): string {
  const ms = parseUtc(utc)
  if (Number.isNaN(ms)) return ''
  const w = wallClock(ms, timeZone)
  return `${pad(w.h)}:${pad(w.min)}`
}

/** Today in the household zone (YYYY-MM-DD). */
export function todayIn(timeZone: string, now = new Date()): string {
  return localDay(now.toISOString(), timeZone)
}

/** A UTC date from the server plus some minutes (same text format). */
export function addMinutes(utc: string, minutes: number): string {
  const ms = parseUtc(utc) + minutes * 60_000
  return Number.isNaN(ms) ? '' : pbDate(ms)
}

/** Minutes from one UTC date to another. */
export function minutesBetween(from: string, to: string): number {
  return Math.round((parseUtc(to) - parseUtc(from)) / 60_000)
}

/** Milliseconds since the epoch of a UTC date from the server. */
export const instant = parseUtc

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

export const monthOf = (day: string): Month => day.slice(0, 7)

export function shiftMonth(month: Month, delta: number): Month {
  const [y, m] = month.split('-').map(Number) as [number, number]
  const index = y * 12 + (m - 1) + delta
  return `${Math.floor(index / 12)}-${pad((index % 12) + 1)}`
}

/** The 42 days (6 weeks from Monday) shown for a month. */
export function monthGrid(month: Month): string[] {
  const first = `${month}-01`
  const [y, m, d] = splitDay(first)
  const weekday = (new Date(Date.UTC(y, m - 1, d)).getUTCDay() + 6) % 7
  const start = addDays(first, -weekday)
  return Array.from({ length: 42 }, (_, i) => addDays(start, i))
}

const fmt = (options: Intl.DateTimeFormatOptions) => new Intl.DateTimeFormat('es-ES', { ...options, timeZone: 'UTC' })
const atNoon = (day: string) => {
  const [y, m, d] = splitDay(day)
  return new Date(Date.UTC(y, m - 1, d, 12))
}

/** "diciembre de 2026". */
export function monthLabel(month: Month): string {
  return fmt({ month: 'long', year: 'numeric' }).format(atNoon(`${month}-15`))
}

/** "miércoles, 2 de diciembre". */
export function dayLabel(day: string): string {
  return fmt({ weekday: 'long', day: 'numeric', month: 'long' }).format(atNoon(day))
}

/** "2 de diciembre". */
export function dayMonthLabel(day: string): string {
  return fmt({ day: 'numeric', month: 'long' }).format(atNoon(day))
}

/** "4 de marzo de 2027". */
export function fullDateLabel(day: string): string {
  return fmt({ day: 'numeric', month: 'long', year: 'numeric' }).format(atNoon(day))
}

/** Weekday name ("jueves"). */
export function weekdayName(day: string): string {
  return fmt({ weekday: 'long' }).format(atNoon(day))
}

/** Agenda group: "Hoy", "Mañana" or "sáb 6 dic". */
export function agendaDayLabel(day: string, today: string): string {
  const diff = daysBetween(today, day)
  if (diff === 0) return 'Hoy'
  if (diff === 1) return 'Mañana'
  return fmt({ weekday: 'short', day: 'numeric', month: 'short' }).format(atNoon(day)).replace(',', '').replace(/\./g, '')
}

/** Weekday initials for the month header, Monday first. */
export const WEEKDAY_INITIALS: [string, string][] = [
  ['L', 'lunes'], ['M', 'martes'], ['X', 'miércoles'], ['J', 'jueves'], ['V', 'viernes'], ['S', 'sábado'], ['D', 'domingo'],
]
