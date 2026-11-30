// How a task repeats (D1), in words. The server computes every date; this
// only describes the choice and checks it before sending, with the server's
// own messages.

export type RepeatKind = 'every_days' | 'weekdays' | 'monthly'
export type Weekday = 'mon' | 'tue' | 'wed' | 'thu' | 'fri' | 'sat' | 'sun'

export type Repeat = { repeat: RepeatKind; interval_days: number; weekdays: Weekday[]; month_day: number }

export const WEEKDAYS: [Weekday, string][] = [
  ['mon', 'lunes'], ['tue', 'martes'], ['wed', 'miércoles'], ['thu', 'jueves'], ['fri', 'viernes'], ['sat', 'sábado'], ['sun', 'domingo'],
]

export const MAX_INTERVAL = 365

/** Weekdays in order from Monday, without repeats. */
export function sortWeekdays(days: readonly string[]): Weekday[] {
  return WEEKDAYS.map(([id]) => id).filter((id) => days.includes(id))
}

function joinList(words: string[]): string {
  if (words.length <= 1) return words.join('')
  return `${words.slice(0, -1).join(', ')} y ${words[words.length - 1]}`
}

/** The server's message for an incoherent repetition, or null. */
export function repeatProblem(r: Repeat): string | null {
  if (r.repeat === 'every_days' && !(Number.isInteger(r.interval_days) && r.interval_days >= 1 && r.interval_days <= MAX_INTERVAL)) {
    return 'La repetición debe ser entre 1 y 365 días.'
  }
  if (r.repeat === 'weekdays' && !sortWeekdays(r.weekdays).length) return 'Elige al menos un día de la semana.'
  if (r.repeat === 'monthly' && !(Number.isInteger(r.month_day) && r.month_day >= 1 && r.month_day <= 31)) {
    return 'Elige el día del mes (del 1 al 31).'
  }
  return null
}

/** "Cada día", "Cada martes y viernes", "El día 31 de cada mes (o el último)"; '' when incomplete. */
export function repeatSummary(r: Repeat): string {
  if (repeatProblem(r)) return ''
  if (r.repeat === 'every_days') return r.interval_days === 1 ? 'Cada día' : `Cada ${r.interval_days} días`
  if (r.repeat === 'weekdays') {
    const days = sortWeekdays(r.weekdays)
    if (days.length === 7) return 'Todos los días de la semana'
    const names = new Map(WEEKDAYS)
    return `Cada ${joinList(days.map((d) => names.get(d)!))}`
  }
  return r.month_day > 28 ? `El día ${r.month_day} de cada mes (o el último)` : `El día ${r.month_day} de cada mes`
}
