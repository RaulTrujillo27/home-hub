// Days and months in the household time zone. Data is UTC; a month runs from
// 00:00 on day 1 to 00:00 on the next day 1 in the household zone, like the
// server's report. A chosen day is stored as 12:00 local time (in UTC), so it
// never moves to another day or month.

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

/** The chosen day (YYYY-MM-DD) at 12:00 in the household zone, in UTC for the server. */
export function noonUtc(day: string, timeZone: string): string {
  const [y, m, d] = splitDay(day)
  return pbDate(zonedToUtc(y, m, d, 12, timeZone))
}

/** UTC bounds [start, end) of a local month, for the records filter. */
export function monthRange(month: Month, timeZone: string): { start: string; end: string } {
  const [y, m] = month.split('-').map(Number) as [number, number]
  const next = m === 12 ? [y + 1, 1] : [y, m + 1]
  return { start: pbDate(zonedToUtc(y, m, 1, 0, timeZone)), end: pbDate(zonedToUtc(next[0]!, next[1]!, 1, 0, timeZone)) }
}

/** Local day (YYYY-MM-DD) of a UTC date from the server; '' when invalid. */
export function localDay(utc: string, timeZone: string): string {
  const ms = new Date(utc.replace(' ', 'T')).getTime()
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

export function shiftMonth(month: Month, delta: number): Month {
  const [y, m] = month.split('-').map(Number) as [number, number]
  const index = y * 12 + (m - 1) + delta
  return `${Math.floor(index / 12)}-${pad((index % 12) + 1)}`
}

/** "noviembre de 2026", or "nov" with `short`. */
export function monthLabel(month: Month, opts: { short?: boolean } = {}): string {
  const [y, m] = month.split('-').map(Number) as [number, number]
  const options: Intl.DateTimeFormatOptions = opts.short ? { month: 'short' } : { month: 'long', year: 'numeric' }
  return new Intl.DateTimeFormat('es-ES', { ...options, timeZone: 'UTC' }).format(new Date(Date.UTC(y, m - 1, 15))).replace('.', '')
}

/** Month name alone: "noviembre". */
export function monthName(month: Month): string {
  const [y, m] = month.split('-').map(Number) as [number, number]
  return new Intl.DateTimeFormat('es-ES', { month: 'long', timeZone: 'UTC' }).format(new Date(Date.UTC(y, m - 1, 15)))
}

/** "sábado, 28 de noviembre". */
export function dayLabel(day: string): string {
  const [y, m, d] = splitDay(day)
  return new Intl.DateTimeFormat('es-ES', { weekday: 'long', day: 'numeric', month: 'long', timeZone: 'UTC' }).format(new Date(Date.UTC(y, m - 1, d, 12)))
}

/** Entries (already newest first) grouped by their local day, keeping the order. */
export function groupByDay<T extends { date: string }>(items: T[], timeZone: string): { day: string; items: T[] }[] {
  const groups: { day: string; items: T[] }[] = []
  for (const item of items) {
    const day = localDay(item.date, timeZone)
    const last = groups[groups.length - 1]
    if (last?.day === day) last.items.push(item)
    else groups.push({ day, items: [item] })
  }
  return groups
}
