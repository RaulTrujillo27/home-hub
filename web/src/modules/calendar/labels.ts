// Texts of an occurrence's time in the household zone.
import type { Occurrence } from './api'
import { dayLabel, localDay, localTime } from './days'

/** "Todo el día" or "11:30 – 12:30" in the household zone. */
export function timeRange(o: Pick<Occurrence, 'all_day' | 'start' | 'end'>, timeZone: string): string {
  return o.all_day ? 'Todo el día' : `${localTime(o.start, timeZone)} – ${localTime(o.end, timeZone)}`
}

/** "Hasta el lunes, 7 de diciembre" when the occurrence goes on after `day`. */
export function untilLabel(o: Pick<Occurrence, 'all_day' | 'end' | 'days'>, day: string, timeZone: string): string {
  const last = o.all_day ? localDay(o.end, timeZone) : (o.days[o.days.length - 1] ?? day)
  return last > day ? `Hasta el ${dayLabel(last)}` : ''
}
