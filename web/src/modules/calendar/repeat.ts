// Natural-language text of a repetition (the server computes the days; the
// web only describes them, spec §1 and D2).
import { dayMonthLabel, fullDateLabel, weekdayName } from './days'

export type RepeatKind = 'none' | 'daily' | 'weekly' | 'monthly' | 'yearly'

export const REPEAT_OPTIONS: [RepeatKind, string][] = [
  ['none', 'No se repite'],
  ['daily', 'Cada día'],
  ['weekly', 'Cada semana'],
  ['monthly', 'Cada mes'],
  ['yearly', 'Cada año'],
]

/** "los jueves", "los sábados" (lunes…viernes do not change in the plural). */
function weekdayPlural(day: string): string {
  const name = weekdayName(day)
  return `los ${name.endsWith('s') ? name : `${name}s`}`
}

/** "Cada semana, los jueves, hasta el 4 de marzo de 2027" from the first day (YYYY-MM-DD). */
export function repeatSummary(repeat: RepeatKind, firstDay: string, until: string): string {
  if (repeat === 'none' || !firstDay) return 'No se repite'
  const base = {
    daily: 'Todos los días',
    weekly: `Cada semana, ${weekdayPlural(firstDay)}`,
    monthly: `Cada mes, el día ${Number(firstDay.slice(8))}`,
    yearly: `Cada año, el ${dayMonthLabel(firstDay)}`,
  }[repeat]
  return until ? `${base}, hasta el ${fullDateLabel(until)}` : base
}

/** D2: days 29–31 fall on the last day of shorter months; 29 February on the 28th. */
export function repeatWarning(repeat: RepeatKind, firstDay: string): string {
  if (!firstDay) return ''
  const day = Number(firstDay.slice(8))
  if (repeat === 'monthly' && day >= 29) return `Los meses que no tengan día ${day} se repetirá el último día del mes.`
  if (repeat === 'yearly' && firstDay.slice(5) === '02-29') return 'Los años que no son bisiestos se repetirá el 28 de febrero.'
  return ''
}
