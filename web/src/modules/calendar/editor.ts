// Editor state of an event (or of one occurrence) in household-local days
// and times, and its translation to the API fields. Pure functions: the form
// component only wires them.
import type { Color, EventDraft, EventFields, Reminder } from './api'
import { addDays, addMinutes, daysBetween, instant, localDay, localTime, minutesBetween, todayIn, zonedToUtc } from './days'
import type { RepeatKind } from './repeat'

export type EventForm = {
  title: string
  allDay: boolean
  startDay: string
  startTime: string
  endDay: string
  endTime: string
  repeat: RepeatKind
  until: string
  members: string[]
  location: string
  notes: string
  color: Color
  reminder: Reminder
}

export type FormProblems = Partial<Record<'title' | 'end' | 'until', string>>

/** D3: the fixed palette, with its Spanish names; the first one is the default. */
export const COLORS: [Color, string, string][] = [
  ['blue', 'Azul', '#2563EB'],
  ['green', 'Verde', '#16A34A'],
  ['orange', 'Naranja', '#EA580C'],
  ['red', 'Rojo', '#DC2626'],
  ['purple', 'Morado', '#9333EA'],
  ['teal', 'Turquesa', '#0D9488'],
  ['pink', 'Rosa', '#DB2777'],
  ['gray', 'Gris', '#64748B'],
]

export const colorHex = (c: string) => COLORS.find(([id]) => id === c)?.[2] ?? COLORS[0]![2]
export const colorName = (c: string) => COLORS.find(([id]) => id === c)?.[1] ?? COLORS[0]![1]

const REMINDERS: [Reminder, string][] = [
  ['none', 'Sin recordatorio'],
  ['10m', '10 minutos antes'],
  ['1h', '1 hora antes'],
  ['1d', 'El día antes'],
]

/** D4: an all-day event only allows none or the day before. */
export function reminderOptions(allDay: boolean): [Reminder, string][] {
  return allDay ? REMINDERS.filter(([id]) => id === 'none' || id === '1d') : REMINDERS
}

export const reminderLabel = (r: string) => REMINDERS.find(([id]) => id === r)?.[1] ?? 'Sin recordatorio'

/** End = start + `minutes`, in local day and time. */
function endAfter(day: string, time: string, minutes: number, timeZone: string) {
  const end = addMinutes(zonedToUtc(day, time, timeZone), minutes)
  return { endDay: localDay(end, timeZone), endTime: localTime(end, timeZone) }
}

/**
 * A new event on `day`: today starts at the next whole hour, other days at
 * 10:00; one hour long; everyone ("Toda la casa"), first colour, no reminder.
 */
export function newForm(day: string, timeZone: string, now = new Date()): EventForm {
  let startTime = '10:00'
  if (day === todayIn(timeZone, now)) {
    const hour = Number(localTime(now.toISOString(), timeZone).slice(0, 2))
    startTime = `${String(Math.min(hour + 1, 23)).padStart(2, '0')}:00`
  }
  return {
    title: '', allDay: false, startDay: day, startTime, ...endAfter(day, startTime, 60, timeZone), repeat: 'none', until: '', members: [],
    location: '', notes: '', color: 'blue', reminder: 'none',
  }
}

type Source = EventFields & { repeat?: RepeatKind; repeat_until?: string }

/** The editor filled with an event or an occurrence (UTC dates from the server). */
export function formFrom(r: Source, timeZone: string, notes = r.notes ?? ''): EventForm {
  const startDay = localDay(r.start, timeZone)
  const timed = r.all_day ? { startTime: '10:00', endTime: '11:00' } : { startTime: localTime(r.start, timeZone), endTime: localTime(r.end, timeZone) }
  return {
    title: r.title, allDay: r.all_day, startDay, endDay: localDay(r.end, timeZone) || startDay, ...timed,
    repeat: r.repeat ?? 'none', until: r.repeat && r.repeat !== 'none' && r.repeat_until ? localDay(r.repeat_until, timeZone) : '',
    members: [...(r.members ?? [])], location: r.location ?? '', notes, color: r.color || 'blue', reminder: r.reminder || 'none',
  }
}

/** Length of the event in the editor: minutes (with time) or extra days (all day). */
export function formLength(f: EventForm, timeZone: string): number {
  const n = f.allDay
    ? daysBetween(f.startDay, f.endDay)
    : minutesBetween(zonedToUtc(f.startDay, f.startTime, timeZone), zonedToUtc(f.endDay, f.endTime, timeZone))
  // Half-typed dates: back to the defaults (same day, one hour).
  if (Number.isNaN(n)) return f.allDay ? 0 : 60
  return Math.max(0, n)
}

/** Moves the start; the end follows keeping `length` (minutes or days, see formLength). */
export function moveStart(f: EventForm, startDay: string, startTime: string, length: number, timeZone: string): EventForm {
  if (!startDay || !startTime) return { ...f, startDay, startTime }
  if (f.allDay) return { ...f, startDay, startTime, endDay: addDays(startDay, length) }
  return { ...f, startDay, startTime, ...endAfter(startDay, startTime, length, timeZone) }
}

/** All day on/off: D4 resets a reminder an all-day event cannot have. */
export function setAllDay(f: EventForm, allDay: boolean): EventForm {
  const reminder = allDay && f.reminder !== 'none' && f.reminder !== '1d' ? 'none' : f.reminder
  const endDay = f.endDay < f.startDay ? f.startDay : f.endDay
  return { ...f, allDay, reminder, endDay }
}

/** Problems the user can fix before sending (the server checks everything again). */
export function formProblems(f: EventForm, timeZone: string): FormProblems {
  const p: FormProblems = {}
  if (!f.title.trim()) p.title = 'Escribe el título.'
  if (!f.startDay || !f.endDay || (!f.allDay && (!f.startTime || !f.endTime))) p.end = 'Indica cuándo empieza y cuándo acaba.'
  else if (f.allDay ? f.endDay < f.startDay : instant(zonedToUtc(f.endDay, f.endTime, timeZone)) < instant(zonedToUtc(f.startDay, f.startTime, timeZone)))
    p.end = 'El final no puede ser anterior al inicio.'
  if (f.repeat !== 'none' && f.until && f.until < f.startDay) p.until = 'La repetición no puede terminar antes del primer día.'
  return p
}

/** API fields of one occurrence ("solo este"). */
export function formFields(f: EventForm, timeZone: string): EventFields {
  const time = f.allDay
    ? { start: f.startDay, end: f.endDay }
    : { start: zonedToUtc(f.startDay, f.startTime, timeZone), end: zonedToUtc(f.endDay, f.endTime, timeZone) }
  return {
    title: f.title.trim(), all_day: f.allDay, ...time, members: f.members, location: f.location.trim(), notes: f.notes.trim(),
    color: f.color, reminder: f.reminder,
  }
}

/** API fields of an event (create, or edit "todos"). */
export function formDraft(f: EventForm, timeZone: string): EventDraft {
  return { ...formFields(f, timeZone), repeat: f.repeat, repeat_until: f.repeat === 'none' ? '' : f.until }
}

/**
 * Whether saving "todos" changes when the series happens (all day, start,
 * end, repetition or its end): the server then drops every day changed or
 * deleted one by one.
 */
export function timeChanged(before: EventForm, after: EventForm, timeZone: string): boolean {
  if (before.allDay !== after.allDay || before.repeat !== after.repeat) return true
  if ((after.repeat === 'none' ? '' : after.until) !== (before.repeat === 'none' ? '' : before.until)) return true
  const a = formFields(before, timeZone)
  const b = formFields(after, timeZone)
  return a.start !== b.start || a.end !== b.end
}
