// Pure logic of the proposal cards: what each one says, what confirm gets
// back and the local checks before saving. The server validates everything
// again (CA-6); these only spare a round trip.
import {
  MAX_CHORE_TITLE, MAX_EVENT_TITLE, MAX_NAME, MAX_QUANTITY, MAX_UNIT,
  type Card, type ChoreRepeat, type EventRepeat, type Kind, type Target, type Weekday,
} from './api'

/** A card being edited, with a key that survives removing others. */
export type Draft = Card & { key: string }

export const toDrafts = (items: Card[]): Draft[] => items.map((c, i) => ({ ...c, key: `c${i}` }))

export const KIND_INFO: Record<Kind, { icon: string; label: string; module: Target; page: string }> = {
  shopping: { icon: '🛒', label: 'Compra', module: 'shopping', page: 'Ver la compra' },
  event: { icon: '📅', label: 'Calendario', module: 'calendar', page: 'Ver el calendario' },
  chore: { icon: '🧹', label: 'Tareas', module: 'chores', page: 'Ver las tareas' },
}

export const EVENT_REPEATS: [EventRepeat, string][] = [
  ['none', 'No se repite'], ['daily', 'Cada día'], ['weekly', 'Cada semana'], ['monthly', 'Cada mes'], ['yearly', 'Cada año'],
]
export const CHORE_REPEATS: [ChoreRepeat, string][] = [
  ['once', 'Una vez'], ['every_days', 'Cada X días'], ['weekdays', 'Ciertos días de la semana'], ['monthly', 'Cada mes'],
]
export const WEEKDAYS: [Weekday, string, string][] = [
  ['mon', 'L', 'lunes'], ['tue', 'M', 'martes'], ['wed', 'X', 'miércoles'], ['thu', 'J', 'jueves'],
  ['fri', 'V', 'viernes'], ['sat', 'S', 'sábado'], ['sun', 'D', 'domingo'],
]

export const titleOf = (c: Card) => (c.kind === 'shopping' ? c.name : c.title) ?? ''

const DAY = /^\d{4}-\d{2}-\d{2}$/

/** "martes, 8 de diciembre" for a household-local YYYY-MM-DD (no zone conversion: it already is local). */
export function dayLabel(day: string): string {
  if (!DAY.test(day)) return day
  const d = new Date(`${day}T12:00:00Z`)
  if (Number.isNaN(d.getTime())) return day
  return new Intl.DateTimeFormat('es-ES', { weekday: 'long', day: 'numeric', month: 'long', timeZone: 'UTC' }).format(d)
}

export function joinList(parts: string[]): string {
  if (parts.length <= 1) return parts[0] ?? ''
  return `${parts.slice(0, -1).join(', ')} y ${parts.at(-1)}`
}

function quantityLabel(c: Card): string {
  if (!c.quantity) return c.unit ?? ''
  const n = new Intl.NumberFormat('es-ES', { maximumFractionDigits: 2 }).format(c.quantity)
  return c.unit ? `${n} ${c.unit}` : n
}

function choreRepeatLabel(c: Card): string {
  switch (c.repeat) {
    case 'every_days': {
      const n = c.interval_days ?? 0
      if (n === 1) return 'cada día'
      if (n === 7) return 'cada semana'
      return `cada ${n} días`
    }
    case 'weekdays': {
      const names = WEEKDAYS.filter(([id]) => c.weekdays?.includes(id)).map(([, , name]) => `los ${/s$/.test(name) ? name : `${name}s`}`)
      return names.length ? joinList(names) : 'algunos días'
    }
    case 'monthly':
      return c.month_day ? `cada mes, el día ${c.month_day}` : 'cada mes'
    default:
      return c.first_day ? dayLabel(c.first_day) : 'sin fecha'
  }
}

/**
 * The details line of a card, as the person reads it before saving:
 * "2 l", "martes, 8 de diciembre · 17:00 · Ana", "los jueves · Luis".
 */
export function details(c: Card, personName: (id: string) => string): string[] {
  const who = (empty: string) => (c.people?.length ? joinList(c.people.map(personName)) : c.ask_who ? '¿Quién?' : empty)
  switch (c.kind) {
    case 'shopping': {
      const out = [quantityLabel(c)].filter(Boolean)
      if (c.list) out.push('en la lista que has dicho')
      return out
    }
    case 'event': {
      const out = [c.day ? dayLabel(c.day) : 'Falta el día', c.time ? c.time : 'todo el día']
      const rep = EVENT_REPEATS.find(([id]) => id === c.repeat && id !== 'none')
      if (rep) out.push(rep[1].toLowerCase())
      out.push(who('toda la casa'))
      return out
    }
    case 'chore': {
      const out = [choreRepeatLabel(c)]
      if (c.repeat && c.repeat !== 'once' && c.first_day) out.push(`desde el ${dayLabel(c.first_day)}`)
      out.push(who('cualquiera'))
      return out
    }
  }
}

/** A problem the person must fix on this card before saving, or null. */
export function problem(c: Card): string | null {
  const title = titleOf(c).trim()
  const max = c.kind === 'shopping' ? MAX_NAME : c.kind === 'event' ? MAX_EVENT_TITLE : MAX_CHORE_TITLE
  if (!title) return 'Falta el nombre.'
  if ([...title].length > max) return `El nombre no puede tener más de ${max} caracteres.`
  if (c.kind === 'shopping') {
    const q = c.quantity ?? 0
    if (!Number.isFinite(q) || q < 0 || q > MAX_QUANTITY) return 'La cantidad no es válida.'
    if ([...(c.unit ?? '')].length > MAX_UNIT) return 'La unidad no es válida.'
  }
  if (c.kind === 'event' && !c.day) return 'Elige el día.'
  if (c.kind === 'chore') {
    if (c.repeat === 'every_days' && !((c.interval_days ?? 0) >= 1)) return 'Indica cada cuántos días.'
    if (c.repeat === 'weekdays' && !c.weekdays?.length) return 'Elige al menos un día de la semana.'
    if (c.repeat === 'monthly' && !((c.month_day ?? 0) >= 1 && (c.month_day ?? 0) <= 31)) return 'Elige el día del mes.'
  }
  return null
}

/** The card as confirm takes it: only the fields of its kind and repetition, never `ask_who` nor the key. */
export function forConfirm(d: Draft): Card {
  const people = d.people?.length ? { people: d.people } : {}
  switch (d.kind) {
    case 'shopping':
      return {
        kind: 'shopping', name: (d.name ?? '').trim(),
        ...(d.quantity ? { quantity: d.quantity } : {}),
        ...(d.unit?.trim() ? { unit: d.unit.trim() } : {}),
        ...(d.list ? { list: d.list } : {}),
      }
    case 'event':
      return {
        kind: 'event', title: (d.title ?? '').trim(), repeat: d.repeat ?? 'none',
        ...(d.day ? { day: d.day } : {}),
        ...(d.time ? { time: d.time } : {}),
        ...people,
      }
    case 'chore': {
      const repeat = (d.repeat ?? 'once') as ChoreRepeat
      return {
        kind: 'chore', title: (d.title ?? '').trim(), repeat,
        ...(repeat === 'every_days' ? { interval_days: d.interval_days } : {}),
        ...(repeat === 'weekdays' ? { weekdays: WEEKDAYS.map(([id]) => id).filter((id) => d.weekdays?.includes(id)) } : {}),
        ...(repeat === 'monthly' ? { month_day: d.month_day } : {}),
        ...(d.first_day ? { first_day: d.first_day } : {}),
        ...people,
      }
    }
  }
}

/**
 * Hand-off of the panel widget's sentence to the assistant page: kept only
 * in this module's memory (never in the URL, the history state, which the
 * browser may write to disk, nor any storage) and only for one household.
 */
let handoff: { householdId: string; text: string } | null = null

export function handOff(householdId: string, text: string) {
  handoff = { householdId, text }
}

/** The sentence handed off for this household ('' if none); `clearHandOff` forgets it. */
export const peekHandOff = (householdId: string) => (handoff?.householdId === householdId ? handoff.text : '')

export function clearHandOff() {
  handoff = null
}
